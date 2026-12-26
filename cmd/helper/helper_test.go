package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/route"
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
	if v.settings(); v.bad != nil || !strings.Contains(strings.Join(route.Env(), " "), proxy) || v.every != 365*24*time.Hour {
		t.Fatalf("%v, every %v", v.bad, v.every)
	}
	if err := os.Remove(filepath.Join(folder, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if changed := v.settings(); !changed || v.bad != errNoSettings || !strings.Contains(strings.Join(route.Env(), " "), proxy) {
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
