package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/route"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

func TestSettingsVanish(t *testing.T) {
	defer route.Use("")
	folder, state := t.TempDir(), t.TempDir()
	start := func() *server {
		return &server{desk: folder, options: options{state: state}, Syncer: &playlist.Syncer{State: &playlist.State{}}, start: desk.Settings{Limit: 7, Hours: 24}}
	}
	v := start()
	if v.settings(); v.bad != nil || v.Limit != 7 {
		t.Fatalf("before the plugin saved any: %v, limit %d", v.bad, v.Limit)
	}
	save := func(s desk.Settings) {
		t.Helper()
		if err := desk.SaveSettings(folder, s); err != nil {
			t.Fatal(err)
		}
	}
	const proxy = "http://me:secret@proxy.example:1"
	save(desk.Settings{Proxy: proxy, Hours: 9999999})
	if v.settings(); v.bad != nil || !strings.Contains(strings.Join(route.Env(true), " "), proxy) || v.every != 365*24*time.Hour {
		t.Fatalf("%v, every %v", v.bad, v.every)
	}
	if err := os.Remove(filepath.Join(folder, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if changed := v.settings(); !changed || v.bad != errNoSettings || !strings.Contains(strings.Join(route.Env(true), " "), proxy) {
		t.Fatalf("running: %v", v.bad)
	}
	v = start()
	if v.run(context.Background()); v.bad != errNoSettings || v.status.Error == "" || v.Library != nil {
		t.Fatalf("started again: %v", v.bad)
	}
	notes, _ := filepath.Glob(filepath.Join(state, "*"))
	for _, f := range notes {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), "secret") || strings.Contains(string(b), "proxy.example") {
			t.Errorf("%s holds the proxy", f)
		}
	}
	save(desk.Settings{Proxy: proxy, Hours: 24})
	if v.settings(); v.bad != nil {
		t.Fatalf("saved again: %v", v.bad)
	}
}

func TestOptions(t *testing.T) {
	var o options
	if err := o.flags("sync").Parse([]string{"-removed", "/a", "-removed", "/b", "-new-library"}); err != nil || len(o.removed) != 2 || !o.fresh {
		t.Fatalf("%v %+v", err, o)
	}
	// Going on without an archive would fetch its songs again.
	gone := filepath.Join(t.TempDir(), "archive.txt")
	o = options{state: t.TempDir(), archives: files{gone}}
	if _, _, err := o.syncer(); err == nil || !strings.Contains(err.Error(), gone) {
		t.Fatalf("a missing archive: %v", err)
	}
}

func TestScanWithoutTheDisk(t *testing.T) {
	o := options{state: t.TempDir(), music: t.TempDir()}
	s := &playlist.Syncer{}
	if err := o.scan(context.Background(), s, nil); err == nil || !strings.Contains(err.Error(), "-new-library") || s.Library != nil {
		t.Fatalf("an empty folder: %v", err)
	}
	o.fresh, o.removed = true, files{filepath.Join(o.state, "never there")}
	if err := o.scan(context.Background(), s, nil); err != nil || s.Library == nil || s.Removed == nil {
		t.Fatalf("a new library: %v", err)
	}
	if _, err := os.Stat(filepath.Join(o.state, "removed.json")); err != nil {
		t.Error(err)
	}
}

func TestReadSpotify(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // so nothing goes out
	const link = "https://open.spotify.com/track/003vvx7Niy0yvhvHt4a68B"
	// The complaint about the key can only come from the reader for Spotify.
	if err := command(ctx, []string{"read", link}); err == nil || !strings.Contains(err.Error(), "Spotify client ID") {
		t.Fatal(err)
	}
}

func TestWritable(t *testing.T) {
	dir := t.TempDir()
	if err := writable(dir); err != nil {
		t.Error(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if err := writable(dir, filepath.Join(dir, "none")); err == nil || !strings.Contains(err.Error(), "none") {
		t.Errorf("a missing folder gave %v", err)
	}
}

func TestAlone(t *testing.T) {
	dir := t.TempDir()
	f, err := alone(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := alone(dir); err == nil {
		t.Error("two helpers share a folder")
	}
	f.Close()
	if f, err = alone(dir); err != nil {
		t.Error(err)
	}
	f.Close()
}

func TestRested(t *testing.T) {
	defer route.Use("")
	for _, c := range []struct {
		what string
		last string
		list playlist.List
		want bool
	}{
		{"never ran", "", playlist.List{Read: time.Now()}, false},
		{"ran a moment ago", `{"last":"` + time.Now().Format(time.RFC3339) + `","next":"2100-01-01T00:00:00Z"}`, playlist.List{Read: time.Now()}, true},
		{"was due", `{"last":"2020-01-01T00:00:00Z","next":"2020-01-02T00:00:00Z"}`, playlist.List{Read: time.Now()}, false},
		{"was cut short", `{"last":"2020-01-01T00:00:00Z","next":"0001-01-01T00:00:00Z"}`, playlist.List{Read: time.Now()}, false},
		{"ran before the clock went back", `{"last":"2090-01-01T00:00:00Z","next":"2100-01-01T00:00:00Z"}`, playlist.List{Read: time.Now()}, false},
		{"has a new link", `{"last":"` + time.Now().Format(time.RFC3339) + `","next":"2100-01-01T00:00:00Z"}`, playlist.List{}, false},
	} {
		state := t.TempDir()
		v := &server{desk: t.TempDir(), every: time.Hour, options: options{state: state, music: t.TempDir(), fresh: true, dry: true},
			Syncer: &playlist.Syncer{State: &playlist.State{Lists: []*playlist.List{&c.list}}}, start: desk.Settings{Hours: 24}}
		if c.last != "" {
			if err := os.WriteFile(v.lastFile(), []byte(c.last), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := desk.SaveSettings(v.desk, v.start); err != nil {
			t.Fatal(err)
		}
		if got := v.rested(context.Background()); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
		if c.want && (v.Library == nil || v.status.Running || time.Until(v.status.Next) > 25*time.Hour) {
			t.Errorf("%s: %+v", c.what, v.status)
		}
	}
}

// still is a site where nothing new appears.
type still struct {
	playlist.Remote
	runs *int
}

func (s still) Read(context.Context, string) (string, string, []upload.Track, error) {
	*s.runs++
	return "Gym", "playlist", []upload.Track{{Sure: true, Track: spotify.Track{ID: "a", Title: "One", Artists: []string{"Band"}}}}, nil
}

func started(t *testing.T) (v *server, runs *int) {
	t.Helper()
	runs = new(int)
	lib := library.New([]library.File{{Path: "1", Title: "One", Artists: []string{"Band"}}})
	v = &server{desk: t.TempDir(), scanned: time.Now(), options: options{state: t.TempDir()},
		Syncer: &playlist.Syncer{State: &playlist.State{Fetched: map[string]bool{}}, Library: lib, Remote: still{runs: runs}, Now: time.Now, Say: t.Logf,
			Save: func() error { return nil }}, start: desk.Settings{Hours: 24}}
	v.Join([]playlist.Source{{Link: "https://example.com/list"}})
	return v, runs
}

func TestLinksWaitForTheSettings(t *testing.T) {
	defer route.Use("")
	v, runs := started(t)
	if v.run(context.Background()); v.bad != errNotYet || *runs != 0 {
		t.Fatalf("before the plugin was there: %v, read %d times", v.bad, *runs)
	}
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	if v.run(context.Background()); v.bad != nil || *runs != 1 || v.status.Error != "" {
		t.Fatalf("after: %v, %q, read %d times", v.bad, v.status.Error, *runs)
	}
}

func TestPlaylistsThatCannotBeWritten(t *testing.T) {
	defer route.Use("")
	v, runs := started(t)
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	above := filepath.Join(t.TempDir(), "gone")
	v.out = filepath.Join(above, "lists")
	v.run(context.Background())
	if v.missed.IsZero() || !strings.HasPrefix(v.status.Error, noList) || time.Until(v.status.Next) < 23*time.Hour {
		t.Fatalf("%q, next in %v", v.status.Error, time.Until(v.status.Next))
	}
	if err := os.Mkdir(above, 0o755); err != nil {
		t.Fatal(err)
	}
	if v.list(); !v.missed.IsZero() || v.status.Error != "" || *runs != 1 {
		t.Errorf("%q after %d runs", v.status.Error, *runs)
	}
	if _, err := os.Stat(filepath.Join(v.out, "Gym.m3u")); err != nil {
		t.Error(err)
	}
}

func TestBrokenRunsComeLessOften(t *testing.T) {
	defer route.Use("")
	v, _ := started(t)
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	v.Save = func() error { return errors.New("disk full") }
	for _, want := range []time.Duration{10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 80 * time.Minute, 160 * time.Minute, tryNext, tryNext} {
		v.run(context.Background())
		if got := time.Until(v.status.Next).Round(time.Minute); got != want {
			t.Errorf("next in %v, want %v", got, want)
		}
	}
	v.Save = func() error { return nil }
	if v.run(context.Background()); v.broken != 0 || time.Until(v.status.Next) < 23*time.Hour {
		t.Errorf("%d broken, next in %v", v.broken, time.Until(v.status.Next))
	}
}
