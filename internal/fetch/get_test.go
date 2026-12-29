package fetch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"AC/DC - Back": "AC_DC - Back", "../../etc/passwd": "_._.._etc_passwd", "...": "_", "Бумеранг": "Бумеранг", "What?": "What_",
	} {
		if got := FileName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if n := len(FileName(strings.Repeat("Ъ", 300))); n > 180 {
		t.Errorf("%d bytes", n)
	}
}

// Some lyrics are longer than an argument of a program may be.
func TestLongLyrics(t *testing.T) {
	g, inbox, _ := workshop(t)
	got := filepath.Join(t.TempDir(), "job")
	stub, _ := exec.LookPath("python3")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\ncat > "+got+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("la ", 100_000)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"plainLyrics": text})
	}))
	defer s.Close()
	g.Lyrics = s.URL
	if r, err := g.GetPicked(context.Background(), one, "aaaaaaaaaaa", inbox); err != nil || r.Lyrics != "plain" {
		t.Fatalf("%+v %v", r, err)
	}
	var job struct{ Lyrics string }
	if b, err := os.ReadFile(got); err != nil || json.Unmarshal(b, &job) != nil || job.Lyrics != text {
		t.Errorf("the tagger got %d letters: %v", len(job.Lyrics), err)
	}
}

// TestTagger runs the real tag.py, where mutagen and ffmpeg are installed.
func TestTagger(t *testing.T) {
	if exec.Command("python3", "-c", "import mutagen").Run() != nil || exec.Command("ffmpeg", "-version").Run() != nil {
		t.Skip("needs mutagen and ffmpeg")
	}
	at := filepath.Join(t.TempDir(), "song.opus")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=1", at).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	g := &Getter{}
	g.Tagger, _ = filepath.Abs("../../helper/tag.py")
	song := one
	song.Title = "Ünö"
	job := map[string]any{"genres": nil, "file": at, "cover": at + ".jpg", "lyrics": strings.Repeat("la ", 100_000), "gain": 1, "source": "x", "track": song}
	if err := g.tag(context.Background(), job); err != nil { // the cover is not there
		t.Fatal(err)
	}
	title := func() string {
		b, _ := exec.Command("python3", "-c", "import sys; from mutagen.oggopus import OggOpus; s = OggOpus(sys.argv[1]); print(ascii(s['title'][0]), len(s['lyrics'][0]))", at).Output()
		return strings.TrimSpace(string(b))
	}
	if got := title(); got != `'\xdcn\xf6' 300000` {
		t.Errorf("got %s", got)
	}
	song.Title = "Two"
	if err := g.Rename(context.Background(), at, song); err != nil || title() != "'Two' 300000" {
		t.Errorf("%s %v", title(), err)
	}
}
