package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/library"
)

// The work moves from a helper into the plugin like this: the page leaves the
// note desk.Move, the helper copies all it remembers to the shared folder and
// never works again, and the plugin takes the copy and begins. At no time do
// both work.
const (
	movedDir   = "moved"     // in the shared folder, holds the copy
	movedDone  = "done.json" // in the copy, written last
	movedNote  = "moved"     // in the helper's state folder: it must not work again
	insideNote = "inside"    // in the shared folder: the plugin works
)

// errInside stops a helper once the plugin does the work.
var errInside = errors.New("the plugin does the work itself now, so the helper does nothing; stop it and remove its container")

// memories are the files a new home needs. What is left out is made anew.
var memories = []string{"sync.json", "library.json", "removed.json", "last-run.json"}

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// canMove says why the work cannot go to the plugin.
func (v *server) canMove() error {
	if !v.filing || v.dry {
		return errors.New("only a helper that files songs can hand its work over; it runs without -file, or with -dry")
	}
	return nil
}

// handOver copies what the helper remembers for the plugin and ends its work.
func (v *server) handOver() error {
	to := filepath.Join(v.desk, movedDir)
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	for _, dir := range []string{"state", "inbox"} {
		if err := os.MkdirAll(filepath.Join(to, dir), 0o755); err != nil {
			return err
		}
	}
	if err := v.Save(); err != nil {
		return err
	}
	for _, name := range memories {
		if err := library.Duplicate(filepath.Join(v.state, name), filepath.Join(to, "state", name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := copyFiles(v.inbox, filepath.Join(to, "inbox")); err != nil {
		return err
	}
	was := habits{NoBrainz: v.noBrainz}
	if v.out != "" { // a folder the plugin cannot reach becomes the library
		was.Playlists, was.Up = ".", "."
	}
	if in, err := filepath.Rel(v.music, v.out); v.out != "" && err == nil && filepath.IsLocal(in) {
		was.Playlists, was.Up, was.TakeOver = in, v.up, v.takeOver // the word of the owner was for this folder only
	}
	if err := library.Save(filepath.Join(to, "state", habitsFile), was); err != nil {
		return err
	}
	// From here on only the plugin may work, even if this process ends now.
	if err := library.Save(filepath.Join(to, movedDone), was); err != nil {
		return err
	}
	// The plugin removes the copy, so this lasts longer.
	if err := library.Replace(filepath.Join(v.state, movedNote), []byte("The plugin has taken over the work, so the helper does nothing.\n")); err != nil {
		say("cannot remember that the plugin took over: %v", err)
	}
	return nil
}

// gone says whether the helper has handed over its work, now or earlier.
func (v *server) gone() (bool, error) {
	moved, err := exists(filepath.Join(v.state, movedNote))
	if !moved && err == nil {
		moved, err = exists(filepath.Join(v.desk, movedDir, movedDone))
	}
	return moved, err
}

func copyFiles(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			if err := library.Duplicate(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// retired waits for the end, as Docker starts a helper that ends anew.
func (v *server) retired(ctx context.Context) error {
	say("%v", errInside)
	v.status.Moved, v.status.Running, v.status.Doing, v.status.Error = true, false, "", ""
	v.publish()
	<-ctx.Done()
	return nil
}

// Begin says whether the plugin is to do the work itself. It is not while a
// helper works and nobody asked for the move. When the helper has handed over
// its work, that is taken in first.
func (h Home) Begin() (bool, error) {
	if h.Shared == "" {
		return true, nil
	}
	// Without this note the owner may have gone back to the helper since.
	noted, err := exists(filepath.Join(h.Shared, insideNote))
	if err != nil {
		return false, err
	}
	if noted {
		if begun, err := exists(h.state()); begun || err != nil {
			return begun, err
		}
	}
	from := filepath.Join(h.Shared, movedDir)
	done, err := exists(filepath.Join(from, movedDone))
	if err != nil {
		return false, err
	}
	if !done && noted {
		return true, nil // it worked here, but all it knew is gone, as after a new installation
	}
	if !done {
		s, err := desk.Read(h.Shared)
		return err == nil && s.Version == "", err // no helper was ever here
	}
	err = h.takeIn(from)
	return err == nil, err
}

// claim tells a helper not to work on the same library, also one started later.
func (h Home) claim() {
	if h.Shared == "" {
		return
	}
	if err := library.Replace(filepath.Join(h.Shared, insideNote), []byte("The plugin does the work itself, so the helper does nothing.\n")); err != nil {
		say("a helper could not be told that the plugin does the work: %v", err)
	}
}

// ErrOtherMusic means the songs the helper knew are not in the plugin's folder.
var ErrOtherMusic = errors.New("this is not the music folder the helper used; choose that one for the plugin on the Plugins page")

// keep puts a folder that is not empty aside under a free name.
func keep(dir string) error {
	if err := os.Remove(dir); err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for n := 1; ; n++ {
		to := fmt.Sprintf("%s-before-%d", dir, n)
		if taken, err := exists(to); err != nil {
			return err
		} else if !taken {
			say("the downloads that waited here are kept in %s", to)
			return os.Rename(dir, to)
		}
	}
}

func (h Home) takeIn(from string) error {
	var known []library.File
	b, err := os.ReadFile(filepath.Join(from, "state", "library.json"))
	if err == nil {
		err = json.Unmarshal(b, &known)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("what the helper left cannot be read: %w", err)
	}
	if !library.There(h.Music, known) {
		return ErrOtherMusic
	}
	// Older systems let a plugin rename files only within one folder.
	const part = "-arriving"
	for dir, to := range map[string]string{"state": h.state() + part, "inbox": h.inbox() + part} {
		if err := errors.Join(os.RemoveAll(to), os.MkdirAll(to, 0o755)); err != nil {
			return err
		}
		if err := copyFiles(filepath.Join(from, dir), to); err != nil {
			return err
		}
	}
	// What the plugin remembers from before the owner went back to the helper is old.
	if old, err := exists(h.state()); err != nil {
		return err
	} else if old {
		before := h.state() + "-before"
		if err := errors.Join(os.RemoveAll(before), os.Rename(h.state(), before)); err != nil {
			return err
		}
	}
	// Songs of its own may still wait there, and some are kept for a person.
	if err := keep(h.inbox()); err != nil {
		return err
	}
	if err := os.Rename(h.inbox()+part, h.inbox()); err != nil {
		return err
	}
	if err := os.Rename(h.state()+part, h.state()); err != nil { // last, as Begin looks for it
		return err
	}
	h.claim()
	_ = os.RemoveAll(from) // only a copy
	return nil
}
