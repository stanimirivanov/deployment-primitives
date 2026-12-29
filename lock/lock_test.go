package lock_test

import (
	"os"
	"os/exec"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/durable"
	"github.com/stanimirivanov/deployment-primitives/lock"
)

func TestLockCustody(t *testing.T) {
	if dir := os.Getenv("CHECK_LOCK_FDS"); dir != "" {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		for _, fd := range entries {
			path, err := os.Readlink("/proc/self/fd/" + fd.Name())
			if err == nil && (path == dir || path == dir+"/control") {
				t.Fatal("inherited lock descriptor")
			}
		}
		return
	}
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Chmod(dir, 0700))
	path := dir + "/control"
	must(os.WriteFile(path, []byte("existing"), 0600))
	scope := lock.Scope{Directory: dir, Name: "control", RequireEmpty: true}
	if h, err := lock.Acquire(t.Context(), scope); err == nil {
		h.Close()
		t.Fatal("accepted nonempty capture lock")
	}
	scope.RequireEmpty = false
	h, err := lock.Acquire(t.Context(), scope)
	must(err)
	defer h.Close()
	b, err := os.ReadFile(path)
	must(err)
	if string(b) != "existing" {
		t.Fatal("truncated")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockCustody$")
	cmd.Env = []string{"CHECK_LOCK_FDS=" + dir}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	must(os.Symlink(path, dir+"/alias"))
	if durable.ReplaceLocked(h, "alias", nil) == nil {
		t.Fatal("replaced link")
	}
	must(os.Rename(path, path+".old"))
	must(os.WriteFile(path, nil, 0600))
	if durable.CreateOnce(h, "record", nil) == nil {
		t.Fatal("stale lock")
	}
	must(os.Chmod(path, 0644))
	if h, err := lock.Acquire(t.Context(), scope); err == nil {
		h.Close()
		t.Fatal("public lock")
	}
}
