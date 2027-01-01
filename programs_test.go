package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	programs "github.com/Y4JS0N/hymnarr-programs"

	"github.com/Y4JS0N/hymnarr/internal/bundle"
	"github.com/Y4JS0N/hymnarr/internal/child"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/scripts"
)

// The programs the plugin carries must start and do what Hymnarr asks of them.
func TestPrograms(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "programs-old"), 0o755); err != nil {
		t.Fatal(err)
	}
	kit, err := bundle.Open(dir, programs.Alpine)
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "programs-*")); len(left) != 1 || strings.HasSuffix(left[0], "old") {
		t.Errorf("there are %v", left)
	}
	old := scripts.Dir
	child.Start, scripts.Dir = kit.Start, kit.Scripts()
	defer func() { child.Start, scripts.Dir = nil, old }()
	run := func(name string, args ...string) string {
		t.Helper()
		b, err := child.Command(context.Background(), false, name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, b)
		}
		return string(b)
	}
	music := t.TempDir()
	song, cover := filepath.Join(music, "song.opus"), filepath.Join(dir, "cover.jpg")
	run("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=2", "-metadata", "description=noise", song)
	run("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=640x360:duration=1", "-frames:v", "1",
		"-vf", "crop='min(iw,ih)':'min(iw,ih)',scale='min(1000,iw)':-1", "-q:v", "3", cover)
	if out := run("ffmpeg", "-nostdin", "-hide_banner", "-i", song, "-map", "0:a:0", "-af", "ebur128=framelog=quiet", "-f", "null", "-"); !strings.Contains(out, "LUFS") {
		t.Errorf("no loudness: %s", out)
	}
	if out := run("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", song); !strings.HasPrefix(out, "2.") {
		t.Errorf("the song is %s long", out)
	}
	job, _ := json.Marshal(map[string]any{"file": song, "cover": cover, "lyrics": "", "gain": 1.5, "source": "https://youtu.be/aaaaaaaaaaa", "genres": []string{"Pop"},
		"track": map[string]any{"title": "One", "artists": []string{"Band"}, "album_artist": "Band", "album": "", "date": "", "number": 0, "disc": 0, "isrc": ""}})
	tag := child.Command(context.Background(), false, "python3", filepath.Join(scripts.Dir, "tag.py"))
	tag.Stdin = strings.NewReader(string(job))
	if b, err := tag.CombinedOutput(); err != nil {
		t.Fatalf("tags: %v\n%s", err, b)
	}
	lib, err := library.Scanner{Reader: filepath.Join(scripts.Dir, "scan.py")}.Library(context.Background(), music, filepath.Join(dir, "library.json"))
	if err != nil || len(lib.Files) != 1 || lib.Files[0].Title != "One" || lib.Files[0].Upload != "aaaaaaaaaaa" || lib.Files[0].Seconds < 2 {
		t.Fatalf("%v %+v", err, lib)
	}
	// yt-dlp has to find the programs it starts itself.
	b, _ := child.Command(context.Background(), false, "yt-dlp", "--ignore-config", "-v", "--simulate", "--", "file:///nothing").CombinedOutput()
	for _, want := range []string{"yt_dlp_ejs-", "ffmpeg 7", "quickjs-"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("yt-dlp knows no %s: %s", want, b)
		}
	}
}
