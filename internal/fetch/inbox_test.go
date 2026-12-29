package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// workshop puts stand-ins for the programs on the PATH. loads says how often
// something was downloaded.
func workshop(t *testing.T) (g *Getter, inbox string, loads func() int) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	for name, script := range map[string]string{
		"yt-dlp": `echo x >> ` + log + `
while [ "$1" != -o ]; do shift; done
d=$(dirname "$2")
case "$4" in *live) exit 0;; esac
echo sound > "$d/song.opus"
echo '{"id":"aaaaaaaaaaa","title":"Band - One","uploader":"Band","duration":10,"webpage_url":"https://www.youtube.com/watch?v=aaaaaaaaaaa"}' > "$d/song.info.json"`,
		"ffprobe": "echo 10",
		"ffmpeg":  "echo 'I: -10.0 LUFS' >&2",
		"python3": "exit 0",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	s := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(s.Close)
	return &Getter{HTTP: s.Client(), Lyrics: s.URL}, t.TempDir(), func() int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), "x")
	}
}

var one = spotify.Track{ID: "song", Title: "One", Artists: []string{"Band"}}

// A run that is killed once the file is in the inbox has not remembered it, so
// the next one asks for the song again.
func TestAForgottenDownloadIsTakenUp(t *testing.T) {
	g, inbox, loads := workshop(t)
	ctx := context.Background()
	first, err := g.GetPicked(ctx, one, "aaaaaaaaaaa", inbox)
	if err != nil || filepath.Base(first.Path) != "Band - One.opus" {
		t.Fatalf("%+v %v", first, err)
	}
	Clean(inbox)
	for _, get := range []func() (Report, error){
		func() (Report, error) { return g.GetPicked(ctx, one, "aaaaaaaaaaa", inbox) },
		func() (Report, error) { return g.Get(ctx, one, nil, inbox) },
	} {
		if again, err := get(); err != nil || again.Path != first.Path || again.Source.ID != "aaaaaaaaaaa" || loads() != 1 {
			t.Fatalf("%+v %v after %d downloads", again, err, loads())
		}
	}
	// Another upload or another song is not the one that lies there. It gets a
	// name of its own.
	if r, err := g.GetPicked(ctx, one, "bbbbbbbbbbb", inbox); err != nil || filepath.Base(r.Path) != "Band - One (2).opus" || loads() != 2 {
		t.Errorf("%+v %v", r, err)
	}
	other := one
	other.ID = "other"
	if r, err := g.GetPicked(ctx, other, "aaaaaaaaaaa", inbox); err != nil || filepath.Base(r.Path) != "Band - One (3).opus" {
		t.Errorf("%+v %v", r, err)
	}
	// Filed, it can be fetched anew.
	if err := os.Remove(first.Path); err != nil {
		t.Fatal(err)
	}
	if r, err := g.GetPicked(ctx, one, "aaaaaaaaaaa", inbox); err != nil || r.Path != first.Path || loads() != 4 {
		t.Errorf("%+v %v after %d downloads", r, err, loads())
	}
}

func TestAForgottenUploadKeepsItsNames(t *testing.T) {
	g, inbox, loads := workshop(t)
	flat := upload.Track{Link: "https://www.youtube.com/watch?v=aaaaaaaaaaa"}
	flat.ID, flat.Title = "aaaaaaaaaaa", "Band - One"
	a, first, err := g.GetUpload(context.Background(), flat, false, nil, inbox)
	if err != nil || a.Title != "One" {
		t.Fatalf("%+v %v", a, err)
	}
	b, again, err := g.GetUpload(context.Background(), flat, false, nil, inbox)
	if err != nil || b.Title != "One" || !b.Sure || again.Path != first.Path || loads() != 1 {
		t.Errorf("%+v %+v %v", b, again, err)
	}
	// Renamed by a person since, its tags are no longer right.
	flat.Title, flat.Artists = "Uno", []string{"Band"}
	if _, r, err := g.GetUpload(context.Background(), flat, true, nil, inbox); err != nil || filepath.Base(r.Path) != "Band - Uno.opus" {
		t.Errorf("%+v %v", r, err)
	}
}

func TestCleanRemovesOnlyWhatIsOurs(t *testing.T) {
	dir := t.TempDir()
	work, done, err := workFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".get-1/song.webm.part", ".get-1/cover.jpg.raw", ".get-2/lock", ".move-1/song.opus", ".get-3/holiday.jpg", "mine/song.opus", "Band - One.opus"} {
		at := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(notePath(dir, "filed"), []byte(`{"file":"gone.opus","size":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	names := func() (out []string) {
		all, _ := os.ReadDir(dir)
		for _, e := range all {
			out = append(out, e.Name())
		}
		return out
	}
	Clean(dir)
	want := []string{".get-3", filepath.Base(work), "Band - One.opus", "mine"}
	slices.Sort(want)
	if got := names(); !slices.Equal(got, want) {
		t.Errorf("left %q, want %q", got, want)
	}
	done()
	if _, err := os.Stat(work); err == nil {
		t.Error("the work folder is still there")
	}
}

func TestYtdlpArguments(t *testing.T) {
	args := strings.Join(ytdlp("/work", "LINK"), "\n") + "\n"
	for _, want := range []string{"--downloader\nnative\n", "--downloader-args\nffmpeg_i:-protocol_whitelist file,pipe\n", "--match-filters\n!is_live & ", "/bestaudio[format_id!*=preview]\n", "\n--\nLINK\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("%q is missing", want)
		}
	}
	// yt-dlp skips a live stream without an error.
	g, inbox, _ := workshop(t)
	if _, err := g.finish(context.Background(), Report{}, inbox, "x", "live", nil); err == nil || !strings.Contains(err.Error(), "live stream") {
		t.Errorf("%v", err)
	}
}

// Some network shares and USB disks know no hard links.
func TestKeepWithoutHardLinks(t *testing.T) {
	defer func() { link = os.Link }()
	link = func(string, string) error { return errors.New("operation not supported") }
	dir := t.TempDir()
	for _, want := range []string{"Band - One.opus", "Band - One (2).opus"} {
		song := filepath.Join(t.TempDir(), "song.opus")
		if err := os.WriteFile(song, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		at, err := keep(song, dir, "", note{Track: upload.Track{Track: one}})
		if b, _ := os.ReadFile(at); err != nil || filepath.Base(at) != want || string(b) != want {
			t.Errorf("%s holds %q: %v", at, b, err)
		}
	}
	if _, err := keep(filepath.Join(dir, "none"), dir, "", note{}); err == nil {
		t.Error("a file that is not there was kept")
	}
	if err := place(filepath.Join(dir, "none"), filepath.Join(dir, "new")); err == nil {
		t.Error("a file that is not there was moved")
	}
	if left, _ := os.ReadDir(dir); len(left) != 2 {
		t.Errorf("left behind: %v", left)
	}
}

func TestCoversComeFromKnownPlaces(t *testing.T) {
	for address, want := range map[string]bool{
		"https://i.scdn.co/image/x": true, "https://i.ytimg.com/vi/x/hq.jpg": true, "https://f4.bcbits.com/img/x.jpg": true, "https://i1.sndcdn.com/x.jpg": true,
		"https://192.168.1.1/x.jpg": false, "https://nas/x.jpg": false, "https://evilscdn.co/x": false, "https://i.scdn.co.evil.example/x": false, "https://i.scdn.co:8443/x": false,
	} {
		if u, _ := url.Parse(address); pictures(u) != want {
			t.Errorf("%s: want %v", address, want)
		}
	}
}
