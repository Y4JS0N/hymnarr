package work

import (
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/Y4JS0N/hymnarr/internal/library"
)

// Older systems refuse a plugin that moves a file to another folder.
func TestTheMoveOnAnOlderSystem(t *testing.T) {
	h := Home{Data: t.TempDir(), Music: t.TempDir(), Shared: t.TempDir()}
	put(t, filepath.Join(h.state(), "sync.json"), "{}")
	from := filepath.Join(h.Shared, movedDir)
	put(t, filepath.Join(from, "inbox/Band - Two.opus"), "two")
	put(t, filepath.Join(from, movedDone), "{}")
	put(t, filepath.Join(from, "state/sync.json"), "{}")
	if err := library.Save(filepath.Join(from, "state/library.json"), []library.File{}); err != nil {
		t.Fatal(err)
	}
	type result struct {
		begun     bool
		err, skip error
	}
	done := make(chan result)
	go func() {
		runtime.LockOSThread() // and never unlocked, so the limit ends with the thread
		if err := confine(); err != nil {
			done <- result{skip: err}
			return
		}
		begun, err := h.Begin()
		done <- result{begun: begun, err: err}
	}()
	r := <-done
	if r.skip != nil {
		t.Skip(r.skip)
	}
	if !r.begun || r.err != nil {
		t.Fatalf("%v, %v", r.begun, r.err)
	}
	for _, path := range []string{"state/sync.json", "state-before/sync.json", "inbox/Band - Two.opus"} {
		if there, _ := exists(filepath.Join(h.Data, path)); !there {
			t.Errorf("%s is missing", path)
		}
	}
}

// confine limits this thread with Landlock. Any rule set that does not speak of
// moves between folders forbids them, as the first version always did.
func confine() error {
	attr := uint64(unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK) // all the first version has
	fd, _, no := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), 8, 0)
	if no != 0 {
		return no
	}
	defer unix.Close(int(fd))
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	if _, _, no = unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); no != 0 {
		return no
	}
	return nil
}
