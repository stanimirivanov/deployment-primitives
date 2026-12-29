// Package archive validates complete, in-memory distributions before visiting files.
package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/stanimirivanov/deployment-primitives/bounded"
)

type Format int

const (
	Tar Format = iota + 1
	TarGzip
	ZIP
)

type Limits struct {
	Format Format
	// Expanded counts the entire decoded tar stream, or ZIP member contents.
	Compressed, Expanded, Entry int64
	Members                     int
}

var ErrArchive = errors.New("invalid or excessive archive")

type member struct {
	name string
	data []byte
}
type staging struct {
	ctx    context.Context
	limits Limits
	files  []member
	names  map[string]bool
}

func read(ctx context.Context, r io.Reader, max int64) ([]byte, error) {
	var buf bytes.Buffer
	if _, e := bounded.Copy(ctx, &buf, r, max); e != nil {
		return nil, ErrArchive
	}
	return buf.Bytes(), nil
}

// Walk borrows r. Callers must stage visitor effects privately and discard
// them on any error. A visitor owns its bytes and must report short writes.
func Walk(ctx context.Context, r io.Reader, l Limits, visit func(string, []byte) error) error {
	if r == nil || visit == nil || l.Compressed <= 0 || l.Expanded <= 0 || l.Entry < 0 || l.Members <= 0 {
		return ErrArchive
	}
	raw, e := read(ctx, r, l.Compressed)
	if e != nil {
		return e
	}
	s := staging{ctx: ctx, limits: l, names: make(map[string]bool)}
	switch l.Format {
	case ZIP:
		e = s.zip(raw)
	case TarGzip:
		b := bytes.NewReader(raw)
		g, err := gzip.NewReader(b)
		if err != nil {
			return ErrArchive
		}
		g.Multistream(false)
		raw, e = read(ctx, g, l.Expanded)
		if g.Close() != nil || e != nil || b.Len() != 0 {
			return ErrArchive
		}
		fallthrough
	case Tar:
		e = s.tar(raw)
	default:
		return ErrArchive
	}
	if e != nil {
		return e
	}
	for _, f := range s.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(f.name, f.data); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *staging) add(name string, r io.Reader, size int64) error {
	if size < 0 || size > s.limits.Entry || len(s.files) >= s.limits.Members || !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") {
		return ErrArchive
	}
	if _, exists := s.names[name]; exists {
		return ErrArchive
	}
	for p := path.Dir(name); p != "."; p = path.Dir(p) {
		if file, exists := s.names[p]; exists {
			if file {
				return ErrArchive
			}
			break
		}
		s.names[p] = false
	}
	s.names[name] = true
	data, e := read(s.ctx, r, size)
	if e != nil || int64(len(data)) != size {
		return ErrArchive
	}
	s.files = append(s.files, member{name, data})
	return nil
}

// Check the end at a record boundary. tar.Reader alone accepts EOF without
// either end block. Only plain regular headers are supported.
func (s *staging) tar(raw []byte) error {
	if int64(len(raw)) > s.limits.Expanded || len(raw)%512 != 0 {
		return ErrArchive
	}
	for len(raw) >= 1024 {
		if clearBytes(raw[:512]) {
			if !clearBytes(raw) {
				return ErrArchive
			}
			return nil
		}
		if raw[156] != 0 && raw[156] != tar.TypeReg {
			return ErrArchive
		}
		tr := tar.NewReader(bytes.NewReader(raw))
		h, e := tr.Next()
		if e != nil || h.Typeflag != tar.TypeReg || h.Linkname != "" || h.Size > int64(len(raw)-512) || s.add(h.Name, tr, h.Size) != nil {
			return ErrArchive
		}
		end := 512 + int(h.Size)
		next := (end + 511) &^ 511
		if !clearBytes(raw[end:next]) {
			return ErrArchive
		}
		raw = raw[next:]
	}
	return ErrArchive
}
func clearBytes(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

func (s *staging) zip(raw []byte) error {
	// Single-disk ZIP32, no comments, prefixes, or appended data.
	if len(raw) < 22 {
		return ErrArchive
	}
	end := raw[len(raw)-22:]
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	count := int(u16(end[10:]))
	offset := int(u32(end[16:]))
	if string(end[:4]) != "PK\x05\x06" || !clearBytes(end[4:8]) || u16(end[20:]) != 0 || count != int(u16(end[8:])) || count > s.limits.Members || offset+int(u32(end[12:])) != len(raw)-22 {
		return ErrArchive
	}
	if !directory(raw[offset:len(raw)-22], count) {
		return ErrArchive
	}
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(z.File) != count {
		return ErrArchive
	}
	pos := 0
	for _, f := range z.File {
		if !f.Mode().IsRegular() || f.NonUTF8 || f.Flags & ^uint16(0x80e) != 0 || f.UncompressedSize64 > uint64(min(s.limits.Entry, s.limits.Expanded)) || f.CompressedSize64 > uint64(offset) || pos+30 > offset {
			return ErrArchive
		}
		local := raw[pos:offset]
		start, err := f.DataOffset()
		if err != nil || string(local[:4]) != "PK\x03\x04" || u16(local[6:]) != f.Flags || u16(local[8:]) != f.Method || int(u16(local[26:])) != len(f.Name) || start != int64(pos+30+len(f.Name)+int(u16(local[28:]))) || start+int64(f.CompressedSize64) > int64(offset) || string(local[30:30+len(f.Name)]) != f.Name {
			return ErrArchive
		}
		pos = int(start) + int(f.CompressedSize64)
		sizes := local[14:26]
		if f.Flags&8 != 0 {
			if !clearBytes(sizes) {
				return ErrArchive
			}
			if pos+12 > offset {
				return ErrArchive
			}
			if string(raw[pos:pos+4]) == "PK\x07\x08" {
				pos += 4
			}
			if pos+12 > offset {
				return ErrArchive
			}
			sizes = raw[pos : pos+12]
			pos += 12
		}
		if u32(sizes) != f.CRC32 || uint64(u32(sizes[4:])) != f.CompressedSize64 || uint64(u32(sizes[8:])) != f.UncompressedSize64 {
			return ErrArchive
		}
		// A ByteReader lets DEFLATE stop at the exact end of its stream.
		compressed := bytes.NewReader(raw[start : int(start)+int(f.CompressedSize64)])
		var r io.ReadCloser
		switch f.Method {
		case zip.Store:
			r = io.NopCloser(compressed)
		case zip.Deflate:
			r = flate.NewReader(compressed)
		default:
			return ErrArchive
		}
		err = s.add(f.Name, r, int64(f.UncompressedSize64))
		if r.Close() != nil || err != nil || compressed.Len() != 0 || crc32.ChecksumIEEE(s.files[len(s.files)-1].data) != f.CRC32 {
			return ErrArchive
		}
		s.limits.Expanded -= int64(f.UncompressedSize64)
	}
	if pos != offset {
		return ErrArchive
	}
	return nil
}

// Validate the directory before zip.NewReader allocates its file list.
// The standard reader tolerates extra bytes and wrapped entry counts.
func directory(b []byte, count int) bool {
	u16 := binary.LittleEndian.Uint16
	for range count {
		if len(b) < 46 || string(b[:4]) != "PK\x01\x02" || u16(b[34:]) != 0 {
			return false
		}
		n := 46 + int(u16(b[28:])) + int(u16(b[30:])) + int(u16(b[32:]))
		if n > len(b) {
			return false
		}
		b = b[n:]
	}
	return len(b) == 0
}
