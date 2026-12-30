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

	"github.com/Y4JS0N/hymnarr/internal/upload"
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
	song.Title, song.Recording = "Ünö", "rec-1"
	job := map[string]any{"genres": nil, "file": at, "cover": at + ".jpg", "lyrics": strings.Repeat("la ", 100_000), "gain": 1, "source": "x", "track": song}
	if err := g.tag(context.Background(), job); err != nil { // the cover is not there
		t.Fatal(err)
	}
	title := func() string {
		b, _ := exec.Command("python3", "-c", "import sys; from mutagen.oggopus import OggOpus; s = OggOpus(sys.argv[1]); print(ascii(s['title'][0]), len(s['lyrics'][0]), s['musicbrainz_trackid'][0])", at).Output()
		return strings.TrimSpace(string(b))
	}
	if got := title(); got != `'\xdcn\xf6' 300000 rec-1` {
		t.Errorf("got %s", got)
	}
	song.Title = "Two"
	if err := g.Rename(context.Background(), at, song); err != nil || title() != "'Two' 300000 rec-1" {
		t.Errorf("%s %v", title(), err)
	}
}

// yt-dlp may give advice in the lines after its error.
func TestTheErrorIsTold(t *testing.T) {
	g, inbox, _ := workshop(t)
	stub, _ := exec.LookPath("yt-dlp")
	script := `#!/bin/sh
echo 'WARNING: old' >&2
echo 'ERROR: [soundcloud] 1: This video is not available from your location due to geo restriction' >&2
echo 'You might want to use a VPN or a proxy server (with --proxy) to workaround.' >&2
exit 1
`
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	song := upload.Track{Link: "https://soundcloud.com/x/y"}
	if _, _, err := g.GetUpload(context.Background(), song, false, nil, inbox); err == nil || !strings.Contains(err.Error(), "geo restriction") {
		t.Errorf("download: %v", err)
	}
	if _, err := upload.Read(context.Background(), song.Link, nil); err == nil || !strings.Contains(err.Error(), "geo restriction") {
		t.Errorf("list: %v", err)
	}
}

// ffprobe warns about files that play well.
func TestWarningsAreNoLength(t *testing.T) {
	workshop(t)
	stub, _ := exec.LookPath("ffprobe")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho '[ogg] bad packet' >&2\necho 10\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if d, err := duration(context.Background(), "x"); err != nil || d != 10 {
		t.Errorf("%v %v", d, err)
	}
}
