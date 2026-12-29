package durable_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/durable"
	"github.com/stanimirivanov/deployment-primitives/lock"
)

func TestPublication(t *testing.T) {
	for _, name := range []string{"", ".capture.lock"} {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		scope := lock.Scope{Directory: dir, Name: name}
		h, err := lock.Acquire(t.Context(), scope)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		_, err = lock.Acquire(ctx, scope)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		data := []byte("original")
		if err := durable.CreateOnce(h, "record", data); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(durable.CreateOnce(h, "record", data), os.ErrExist) {
			t.Fatal("overwrote")
		}
		if retained, err := durable.RetainIdentical(h, "record", data); err != nil || !retained {
			t.Fatal(err)
		}
		if _, err := durable.RetainIdentical(h, "record", []byte("other")); !errors.Is(err, durable.ErrConflict) {
			t.Fatal(err)
		}
		if b, err := durable.Read(h, "record", 8); err != nil || string(b) != "original" {
			t.Fatal(string(b), err)
		}
		if err := durable.ReplaceLocked(h, "record", []byte("next")); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{name, "../x", "a/b", "."} {
			if durable.ReplaceLocked(h, bad, data) == nil {
				t.Fatal(bad)
			}
		}
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
		if durable.ReplaceLocked(h, "record", data) == nil {
			t.Fatal("closed lock")
		}
	}
}
