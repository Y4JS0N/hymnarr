package work

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/child"
	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/route"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
		t.Fatal(err)
	}
}

func begins(t *testing.T, h Home, want bool, wrong error) {
	t.Helper()
	if got, err := h.Begin(); got != want || !errors.Is(err, wrong) {
		t.Fatalf("begins: %v, %v; want %v, %v", got, err, want, wrong)
	}
}

// From the press of the button until the plugin works, the two never both work.
func TestTheWorkMovesIntoThePlugin(t *testing.T) {
	defer route.Use("")
	music := t.TempDir()
	h := Home{Data: t.TempDir(), Music: t.TempDir(), Shared: t.TempDir()}
	put(t, filepath.Join(music, "Band/Singles/One.opus"), "x")
	v := &server{desk: h.Shared, options: options{state: t.TempDir(), inbox: t.TempDir(), music: music, out: filepath.Join(music, "_playlists"), up: "..", filing: true, noBrainz: true}}
	v.status.Answers = map[string]string{}
	v.Syncer = &playlist.Syncer{State: &playlist.State{Fetched: map[string]bool{"x": true}}}
	v.Save = func() error { return library.Save(filepath.Join(v.state, "sync.json"), v.State) }
	if err := library.Save(filepath.Join(v.state, "library.json"), []library.File{{Path: "Band/Singles/One.opus", Title: "One"}}); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(v.state, "removed.json"), "[]")
	put(t, filepath.Join(v.inbox, "Band - Two.opus"), "two")
	put(t, filepath.Join(v.inbox, ".got-2.json"), "{}")
	put(t, filepath.Join(v.inbox, "already here/Three.opus"), "three")
	v.publish()
	begins(t, h, false, nil) // a helper works, and nobody asked

	if err := desk.Leave(h.Shared, "aaaaaaaa", playlist.Ask{Do: desk.Move}); err != nil {
		t.Fatal(err)
	}
	if v.notes(context.Background()); !v.leaves || !v.again {
		t.Fatal("the note was not understood")
	}
	begins(t, h, false, nil)
	if err := v.handOver(); err != nil {
		t.Fatal(err)
	}
	if gone, err := v.gone(); !gone || err != nil {
		t.Fatalf("the helper would work again: %v", err)
	}
	if err := os.Remove(filepath.Join(v.state, movedNote)); err != nil { // as if it ended just before
		t.Fatal(err)
	}
	if gone, _ := v.gone(); !gone {
		t.Fatal("the helper would work again after a crash")
	}

	begins(t, h, false, ErrOtherMusic)
	begins(t, h, false, ErrOtherMusic)
	h.Music = music
	begins(t, h, true, nil)
	begins(t, h, true, nil)
	for path, want := range map[string]bool{"state/sync.json": true, "state/library.json": true, "state/removed.json": true, "state/" + movedNote: false,
		"inbox/Band - Two.opus": true, "inbox/.got-2.json": true, "inbox/already here": false, "inbox-arriving": false, "state-arriving": false} {
		if got, _ := exists(filepath.Join(h.Data, path)); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
	if st, err := playlist.Load(filepath.Join(h.state(), "sync.json")); err != nil || !st.Fetched["x"] {
		t.Errorf("what was fetched is forgotten: %v", err)
	}
	got := h.options()
	for _, want := range []string{filepath.Join(music, "_playlists"), "..", "-removed", "-no-musicbrainz"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q is not in %q", want, got)
		}
	}
	// Back to the helper, and here again: what the helper knows by then counts.
	put(t, filepath.Join(h.state(), "sync.json"), `{"fetched":{"old":true}}`)
	if err := errors.Join(os.Remove(filepath.Join(h.Shared, insideNote)), os.Remove(filepath.Join(v.state, movedNote))); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	v.status.Moved = false
	v.publish()
	put(t, filepath.Join(h.inbox(), "already here/Kept.opus"), "kept")
	begins(t, h, false, nil)
	if err := v.handOver(); err != nil {
		t.Fatal(err)
	}
	begins(t, h, true, nil)
	if st, err := playlist.Load(filepath.Join(h.state(), "sync.json")); err != nil || !st.Fetched["x"] || st.Fetched["old"] {
		t.Errorf("the second move: %v", err)
	}
	for _, name := range []string{"Band - Two.opus", "already here/Kept.opus"} {
		if kept, _ := exists(h.inbox() + "-before-1/" + name); !kept {
			t.Errorf("%s, which waited in the plugin, is gone", name)
		}
	}
	// The plugin was removed and installed again: it begins anew.
	lost := h
	lost.Data = t.TempDir()
	begins(t, lost, true, nil)
	// The helper's own state is still there, but it is told not to use it.
	if err := desk.SaveSettings(h.Shared, desk.Settings{Hours: 24}); err != nil {
		t.Fatal(err)
	}
	if v.settings(); v.bad != errInside {
		t.Errorf("the helper: %v", v.bad)
	}
}

func TestANewPluginBeginsAtOnce(t *testing.T) {
	h := Home{Data: t.TempDir(), Music: t.TempDir()}
	begins(t, h, true, nil)
	h.Shared = t.TempDir() // chosen, but there was never a helper
	begins(t, h, true, nil)
	if got := h.options(); !slices.Contains(got, filepath.Clean(h.Music)) || slices.Contains(got, "-removed") || slices.Contains(got, "-new-library") {
		t.Errorf("%q", got)
	}
}

// HolyArrs passes no downloads on to the owner's proxy, and going out without
// it would show the address it hides.
func TestNoWorkInsideWithAProxy(t *testing.T) {
	defer route.Use("")
	v, runs := started(t)
	v.inside = true
	if err := desk.SaveSettings(v.desk, desk.Settings{Proxy: "http://vpn:8888", Hours: 24}); err != nil {
		t.Fatal(err)
	}
	if v.run(context.Background()); v.bad != errInsideProxy || *runs != 0 {
		t.Errorf("%v, %d lists read", v.bad, *runs)
	}
}

func TestAHelperThatCannotMove(t *testing.T) {
	v := &server{desk: t.TempDir()}
	v.status.Answers = map[string]string{}
	v.Syncer = &playlist.Syncer{State: &playlist.State{}}
	if err := desk.Leave(v.desk, "aaaaaaaa", playlist.Ask{Do: desk.Move}); err != nil {
		t.Fatal(err)
	}
	if v.notes(context.Background()); v.leaves || v.status.Answers["aaaaaaaa"] == "" {
		t.Errorf("it leaves: %v, %q", v.leaves, v.status.Answers)
	}
}

// The owner let the helper replace playlists in its own folder, and in no other.
func TestTakeOverStaysWithItsFolder(t *testing.T) {
	for out, want := range map[string]string{"": "", "lists": ".", "music/lists": "lists"} {
		dir := t.TempDir()
		h := Home{Data: t.TempDir(), Music: filepath.Join(dir, "music"), Shared: t.TempDir()}
		put(t, filepath.Join(h.Music, "One.opus"), "x")
		v := &server{desk: h.Shared, options: options{state: t.TempDir(), inbox: t.TempDir(), music: h.Music, filing: true, takeOver: true}}
		if out != "" {
			v.out = filepath.Join(dir, out)
		}
		v.Syncer = &playlist.Syncer{State: &playlist.State{}, Save: func() error { return nil }}
		if err := v.handOver(); err != nil {
			t.Fatal(err)
		}
		begins(t, h, true, nil)
		got := h.options()
		if slices.Contains(got, "-take-over") != (want == "lists") {
			t.Errorf("%q: take over: %q", out, got)
		}
		if i := slices.Index(got, "-playlists"); (i < 0) != (want == "") || i >= 0 && got[i+1] != filepath.Join(h.Music, want) {
			t.Errorf("%q: playlists: %q", out, got)
		}
	}
}

// The plugin tries again in one process, so a lock left behind would hide the cause.
func TestADamagedMemoryIsNamedEachTime(t *testing.T) {
	defer route.Use("")
	state := t.TempDir()
	put(t, filepath.Join(state, "sync.json"), "{")
	for range 2 {
		err := serve(context.Background(), []string{"-inside", "-state", state, "-inbox", t.TempDir(), "-desk", t.TempDir(), "-library", t.TempDir()}, nil)
		if err == nil || !strings.Contains(err.Error(), "sync.json") {
			t.Errorf("%v", err)
		}
	}
}

// The page shows a status only if its version is new.
func TestEachErrorHasItsVersion(t *testing.T) {
	old := child.Start
	child.Start = func(name string, args []string) (string, []string, []string) { return name, args, nil } // so nothing is unpacked
	defer func() { child.Start = old }()
	said := func(damage string) desk.Status {
		h := Home{Data: t.TempDir(), Music: t.TempDir()}
		put(t, filepath.Join(h.state(), "sync.json"), damage)
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { Inside(ctx, h); close(done) }()
		defer func() { stop(); <-done }()
		for range 500 {
			if s, err := desk.Read(h.Desk()); err == nil && s.Error != "" {
				return s
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no error is shown")
		return desk.Status{}
	}
	if a, b := said("{"), said("[]"); a.Error == b.Error || a.Version == b.Version || a.Version == "1" {
		t.Errorf("%q has version %s, %q has %s", a.Error, a.Version, b.Error, b.Version)
	}
}

// The first start takes a while, and the key must not seem to be missing then.
func TestTheKeyIsThereWhileUnpacking(t *testing.T) {
	old := child.Start
	child.Start = nil
	defer func() { child.Start = old }()
	t.Setenv("SPOTIFY_CLIENT_ID", "id")
	t.Setenv("SPOTIFY_CLIENT_SECRET", "secret")
	h := Home{Data: t.TempDir(), Music: t.TempDir(), Packages: fstest.MapFS{}}
	if err := h.work(context.Background()); err == nil {
		t.Fatal("it works without programs")
	}
	if s, err := desk.Read(h.Desk()); err != nil || s.Doing != "unpack" || !s.Spotify {
		t.Errorf("%q, key %v, %v", s.Doing, s.Spotify, err)
	}
}

// A sync started by hand or by a timer ends with the move too.
func TestNoSyncBesideThePlugin(t *testing.T) {
	defer route.Use("")
	state := t.TempDir()
	put(t, filepath.Join(state, movedNote), "x")
	put(t, filepath.Join(state, "list.txt"), "https://www.youtube.com/watch?v=aaaaaaaaaaa")
	if err := sync(context.Background(), []string{"-state", state, "-library", t.TempDir(), "-inbox", t.TempDir(), "-sources", filepath.Join(state, "list.txt")}, nil); !errors.Is(err, errInside) {
		t.Errorf("%v", err)
	}
}
