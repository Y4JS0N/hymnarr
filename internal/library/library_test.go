package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/match"
)

// The stand-in for scan.py names each song after its file. It counts what it
// read, and fails as a lost disk does for files that hold "away".
const reader = `import json, os, sys
for line in sys.stdin:
    p = json.loads(line)
    open(os.environ["RUNS"], "a").write("x")
    text = open(p).read()
    if text in ("away", "junk"):
        print(json.dumps({"path": p, "error": text, "unread": text == "away"}))
    else:
        print(json.dumps({"path": p, "title": os.path.basename(p)[:-5], "artists": ["Band"], "seconds": 1}))
`

type lab struct {
	*testing.T
	Scanner
	root, state, memory, runs string
	said                      []string
}

func newLab(t *testing.T) *lab {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	l := &lab{T: t, root: t.TempDir(), state: t.TempDir()}
	l.memory, l.runs, l.Reader = filepath.Join(l.state, "library.json"), filepath.Join(l.state, "runs"), filepath.Join(l.state, "scan.py")
	l.Say = func(format string, args ...any) { l.said = append(l.said, fmt.Sprintf(format, args...)) }
	t.Setenv("RUNS", l.runs)
	l.write(l.Reader, reader)
	return l
}

func (l *lab) write(path, text string) {
	l.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
		l.Fatal(err)
	}
}

// songs writes some songs, all with the same text, and returns their paths.
func (l *lab) songs(name string, n int, text string) (paths []string) {
	for i := range n {
		p := filepath.Join(l.root, "Bänd\nTwo", fmt.Sprintf("%s %d.opus", name, i))
		l.write(p, text)
		paths = append(paths, p)
	}
	return paths
}

// scan expects an error of the kind want and returns how many files were read.
func (l *lab) scan(want error) (*Library, int) {
	l.Helper()
	os.Remove(l.runs)
	lib, err := l.Library(context.Background(), l.root, l.memory)
	if !errors.Is(err, want) {
		l.Fatalf("got %v, want %v", err, want)
	}
	b, _ := os.ReadFile(l.runs)
	return lib, len(b)
}

func (l *lab) finds(lib *Library, title string) bool {
	_, ok := lib.Find(match.Song{Title: title, Artists: []string{"Band"}, Seconds: 1})
	return ok
}

func TestScan(t *testing.T) {
	l := newLab(t)
	l.songs("Song", 30, "")
	l.write(filepath.Join(l.root, ".trash", "old.opus"), "")
	l.write(filepath.Join(l.root, "cover.jpg"), "")
	for i, want := range []int{30, 0} { // the second time nothing is read
		lib, n := l.scan(nil)
		if n != want || len(lib.Files) != 30 || !lib.Has("Bänd\nTwo/Song 7.opus") || lib.Files[0].Title == "" {
			t.Fatalf("scan %d read %d: %+v", i, n, lib)
		}
	}
	l.root = t.TempDir()
	l.New = true // says nothing about a library that held songs
	l.scan(ErrShrunk)
}

func TestScanEmptyDisk(t *testing.T) {
	l := newLab(t)
	l.write(filepath.Join(l.root, "readme.txt"), "")
	l.scan(ErrEmpty)
	l.scan(ErrEmpty) // the first scan must not leave a memory that lets this pass
	l.New = true
	if lib, _ := l.scan(nil); len(lib.Files) != 0 {
		t.Fatal(lib.Files)
	}
	l.New = false
	l.scan(ErrEmpty)
	one := l.songs("Song", 1, "")[0]
	l.scan(nil)
	os.Remove(one)
	l.scan(ErrShrunk) // a small library can be away too
}

func TestScanReadsFailuresAgain(t *testing.T) {
	l := newLab(t)
	l.songs("Good", 20, "")
	l.songs("Junk", 10, "junk") // however many, the disk is there
	away := l.songs("Away", aFew, "away")
	was, _ := os.Stat(away[0])
	if lib, _ := l.scan(nil); l.finds(lib, "Away 0") {
		t.Fatal("found without a name")
	}
	if _, n := l.scan(nil); n != 10+aFew {
		t.Fatalf("read %d again", n)
	}
	// The disk is well again; the file itself did not change.
	l.write(away[0], "fine")
	if err := os.Chtimes(away[0], was.ModTime(), was.ModTime()); err != nil {
		t.Fatal(err)
	}
	if lib, _ := l.scan(nil); !l.finds(lib, "Away 0") {
		t.Fatal("never read again")
	}
}

func TestScanLosesTheDisk(t *testing.T) {
	l := newLab(t)
	l.songs("Good", 20, "")
	l.scan(nil)
	away := l.songs("Away", aFew+1, "away")
	for range 3 { // it must not pass because the failures are known by now
		l.scan(ErrUnread)
	}
	for _, p := range away {
		l.write(p, "fine")
	}
	if lib, n := l.scan(nil); n != len(away) || !l.finds(lib, "Away 3") || !l.finds(lib, "Good 3") {
		t.Fatalf("read %d", n)
	}
}

func TestScanOddNames(t *testing.T) {
	l := newLab(t)
	l.songs("Song", 1, "")
	l.write(filepath.Join(l.root, "Beyonc\xe9.mp3"), "")
	l.write(filepath.Join(l.root, "Caf\xe9", "One.mp3"), "")
	l.write(filepath.Join(l.root, "caf\xe9.jpg"), "")
	lib, _ := l.scan(nil)
	if said := strings.Join(l.said, "\n"); len(lib.Files) != 1 || len(l.said) != 2 || !strings.Contains(said, `"Beyonc\xe9.mp3"`) {
		t.Fatalf("%+v %s", lib.Files, said)
	}
}

func TestRemoved(t *testing.T) {
	l := newLab(t)
	second := filepath.Join(t.TempDir(), "trash 2")
	songs := l.songs("Old", 30, "")
	// A memory from when there was one folder holds paths relative to it.
	l.scan(nil)
	removed := func(titles ...string) {
		t.Helper()
		lib, err := l.Removed(context.Background(), []string{l.root, second, l.root, ""}, l.memory)
		if err != nil {
			t.Fatal(err)
		}
		for _, title := range titles {
			if !l.finds(lib, title) {
				t.Fatalf("%s is forgotten", title)
			}
		}
		if len(lib.Files) > 32 {
			t.Fatalf("%d entries", len(lib.Files))
		}
	}
	os.Remove(l.runs)
	removed("Old 7")
	if _, err := os.Stat(l.runs); err == nil {
		t.Error("the old memory was not used")
	}
	for _, p := range songs {
		os.Remove(p)
	}
	l.write(filepath.Join(second, "New.opus"), "")
	removed("Old 7", "New") // emptied, and there is a second folder
	os.RemoveAll(l.root)
	os.RemoveAll(second)
	for range 2 {
		removed("Old 7", "New")
	}
	if !strings.Contains(strings.Join(l.said, "\n"), "no folder "+second) {
		t.Error("nothing was said about the missing folder")
	}
}

// TestReader runs the real scan.py, where mutagen and ffmpeg are installed.
func TestReader(t *testing.T) {
	if exec.Command("python3", "-c", "import mutagen").Run() != nil || exec.Command("ffmpeg", "-version").Run() != nil || os.Getuid() == 0 {
		t.Skip("needs mutagen and ffmpeg, and not to be root")
	}
	l := newLab(t)
	l.Reader, _ = filepath.Abs("../../helper/scan.py")
	l.write(filepath.Join(l.root, "junk.mp3"), "junk")
	l.write(filepath.Join(l.root, "empty.opus"), "")
	var songs []string
	for i := range aFew + 1 {
		p := filepath.Join(l.root, fmt.Sprintf("%d.opus", i))
		if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=1", "-metadata", fmt.Sprintf("title=Song %d", i), "-metadata", "artist=Band", p).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		songs = append(songs, p)
	}
	l.scan(ErrUnread)
	for _, p := range songs {
		os.Chmod(p, 0o644)
	}
	if lib, _ := l.scan(nil); !l.finds(lib, "Song 3") || len(lib.Files) != len(songs)+2 {
		t.Fatalf("%+v", lib.Files)
	}
}

func TestPresent(t *testing.T) {
	l := New([]File{{Path: "a"}, {Path: "b"}, {Path: "c"}})
	l.Remove("a")
	l.Remove("b")
	l.Add(File{Path: "b", Title: "again"})
	got := l.Present()
	if len(got) != 2 || got[0].Path != "c" || got[1].Title != "again" || l.Changes() != 3 {
		t.Errorf("%d changes, %+v", l.Changes(), got)
	}
}

func TestSpotifyLink(t *testing.T) {
	l := New([]File{{Path: "a", Title: "One [Demo 1]", Upload: "aaaaaaaaaaa", Spotify: "3qGHAKgjQruzj6doKkyEb5"}})
	for _, id := range []string{"aaaaaaaaaaa", "3qGHAKgjQruzj6doKkyEb5"} {
		if at, ok := l.Upload(id); !ok || at != "a" {
			t.Errorf("%s is at %q", id, at)
		}
	}
	l.Remove("a")
	if _, ok := l.Upload("3qGHAKgjQruzj6doKkyEb5"); ok {
		t.Error("a removed file is still known")
	}
}

func TestKaraokeAlbum(t *testing.T) {
	files := []File{{Path: "Band/Band Karaoke_ 1989 (2014)/06 Song.mp3", Title: "Song", Artists: []string{"Band"}, Seconds: 219}}
	want := match.Song{Title: "Song", Artists: []string{"Band"}, Seconds: 219}
	if at, ok := New(files).Find(want); ok {
		t.Errorf("took %q for the song", at)
	}
	want.Title = "Song (Karaoke)"
	if _, ok := New(files).Find(want); !ok {
		t.Error("the karaoke version is not found")
	}
	files = append(files, File{Path: "Band/1989/06 Song.mp3", Title: "Song", Artists: []string{"Band"}, Seconds: 219})
	want.Title = "Song"
	if at, _ := New(files).Find(want); at != files[1].Path {
		t.Errorf("found %q", at)
	}
}
