package archive_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"github.com/stanimirivanov/deployment-primitives/archive"
	"io"
	"testing"
)

func pack(t *testing.T, format archive.Format, last string, link bool) []byte {
	t.Helper()
	var b bytes.Buffer
	check := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	if format == archive.ZIP {
		z := zip.NewWriter(&b)
		for i, n := range []string{"a", last} {
			h := &zip.FileHeader{Name: n, Method: zip.Deflate}
			if link && i == 1 {
				h.SetMode(1<<27 | 0777)
			}
			w, e := z.CreateHeader(h)
			check(e)
			_, e = w.Write([]byte("ok"))
			check(e)
		}
		check(z.Close())
		return b.Bytes()
	}
	a := tar.NewWriter(&b)
	for i, n := range []string{"a", last} {
		h := &tar.Header{Name: n, Size: 2}
		if link && i == 1 {
			h.Typeflag = tar.TypeSymlink
			h.Linkname = "a"
			h.Size = 0
		}
		check(a.WriteHeader(h))
		if h.Size > 0 {
			_, e := a.Write([]byte("ok"))
			check(e)
		}
	}
	check(a.Close())
	if format == archive.TarGzip {
		var out bytes.Buffer
		g := gzip.NewWriter(&out)
		_, e := g.Write(b.Bytes())
		check(e)
		check(g.Close())
		return out.Bytes()
	}
	return b.Bytes()
}
func TestAtomicWalk(t *testing.T) {
	for _, f := range []archive.Format{archive.Tar, archive.TarGzip, archive.ZIP} {
		good := pack(t, f, "b", false)
		limits := archive.Limits{Format: f, Compressed: 10000, Expanded: 3072, Members: 2, Entry: 2}
		run := func(data []byte, l archive.Limits, ok bool) {
			t.Helper()
			var seen string
			err := archive.Walk(t.Context(), bytes.NewReader(data), l, func(name string, p []byte) error { seen += name + string(p); return nil })
			if ok && (seen != "aokbok" || err != nil) || !ok && (err == nil || seen != "") {
				t.Fatal(f, err, seen, l)
			}
		}
		run(good, limits, true)
		for _, n := range []string{"./a", "a/b", "/root", "../b", "x/../b", "C:/b"} {
			run(pack(t, f, n, false), limits, false)
		}
		run(pack(t, f, "b", true), limits, false)
		run(good[:len(good)-1], limits, false)
		if f == archive.Tar {
			run(good[:len(good)-1024], limits, false)
		}
		for i := range 4 {
			l := limits
			switch i {
			case 0:
				l.Compressed = int64(len(good) - 1)
			case 1:
				l.Expanded = 3
			case 2:
				l.Members = 1
			case 3:
				l.Entry = 1
			}
			run(good, l, false)
		}
		run(good, limits, true)
	}
}

func TestFraming(t *testing.T) {
	for _, f := range []archive.Format{archive.ZIP, archive.TarGzip, archive.Tar} {
		good := pack(t, f, "b", false)
		limits := archive.Limits{Format: f, Compressed: 10000, Expanded: 3072, Members: 2, Entry: 2}
		check := func(raw []byte, want error) {
			t.Helper()
			calls := 0
			e := archive.Walk(t.Context(), bytes.NewReader(raw), limits, func(string, []byte) error { calls++; return io.ErrShortWrite })
			if e != want || calls != map[error]int{io.ErrShortWrite: 1}[want] {
				t.Fatal(f, e, calls)
			}
		}
		check(good, io.ErrShortWrite)
		bad := bytes.Clone(good)
		switch f {
		case archive.Tar:
			bad[514] = 1
		case archive.TarGzip:
			bad[len(bad)-8] ^= 1
		case archive.ZIP:
			bad = append(bad[:len(bad)-22:len(bad)-22], append([]byte{1}, good[len(good)-22:]...)...)
			bad[len(bad)-10]++
		}
		check(bad, archive.ErrArchive)
		check(pack(t, f, "a", false), archive.ErrArchive)
	}
}

func FuzzWalk(f *testing.F) {
	f.Add([]byte("PK"), byte(3))
	f.Add(make([]byte, 1024), byte(1))
	f.Fuzz(func(t *testing.T, b []byte, kind byte) {
		calls := 0
		err := archive.Walk(t.Context(), bytes.NewReader(b), archive.Limits{Format: archive.Format(kind), Compressed: 65536, Expanded: 65536, Members: 4, Entry: 1024}, func(string, []byte) error { calls++; return nil })
		if calls > 4 || err != nil && calls != 0 {
			t.Fatal("partial output")
		}
	})
}

func TestZIPMemberFraming(t *testing.T) {
	good := pack(t, archive.ZIP, "b", false)
	contradictory := bytes.Clone(good)
	binary.LittleEndian.PutUint32(contradictory[22:], 1234)
	// Extend the declared compressed region past the end of DEFLATE.
	dd := bytes.LastIndex(good, []byte("PK\x07\x08"))
	cd := bytes.LastIndex(good, []byte("PK\x01\x02"))
	tail := append(bytes.Clone(good[:dd]), 'z')
	tail = append(tail, good[dd:]...)
	for _, off := range []int{dd + 1 + 8, cd + 1 + 20, len(tail) - 6} {
		binary.LittleEndian.PutUint32(tail[off:], binary.LittleEndian.Uint32(tail[off:])+1)
	}
	for _, raw := range [][]byte{good, contradictory, tail, good} {
		seen := 0
		err := archive.Walk(t.Context(), bytes.NewReader(raw), archive.Limits{Format: archive.ZIP, Compressed: 1000, Expanded: 4, Entry: 2, Members: 2}, func(string, []byte) error { seen++; return nil })
		if bytes.Equal(raw, good) {
			if err != nil || seen != 2 {
				t.Fatal(err, seen)
			}
		} else if err == nil || seen != 0 {
			t.Error("accepted inconsistent member framing", seen)
		}
	}
}
