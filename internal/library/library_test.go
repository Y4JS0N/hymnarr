package library

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
        print(json.dumps({"path": p, "error": text, "failed": "unread" if text == "away" else ""}))
    elif text == "odd":
        print(json.dumps({"path": p, "title": "Odd", "seconds": float("nan")}))
    elif text == "long":
        print(json.dumps({"path": p, "title": "x" * (5 << 20)}))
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
	l.scan(ErrClosed)
	for _, p := range songs {
		os.Chmod(p, 0o644)
	}
	if lib, _ := l.scan(nil); !l.finds(lib, "Song 3") || len(lib.Files) != len(songs)+2 {
		t.Fatalf("%+v", lib.Files)
	}
}

// The place on the album is read from every kind of tag.
func TestReaderAlbum(t *testing.T) {
	if exec.Command("python3", "-c", "import mutagen").Run() != nil || exec.Command("ffmpeg", "-version").Run() != nil {
		t.Skip("needs mutagen and ffmpeg")
	}
	l := newLab(t)
	l.Reader, _ = filepath.Abs("../../helper/scan.py")
	for _, ext := range []string{"opus", "mp3", "m4a", "flac", "wma"} {
		p := filepath.Join(l.root, "song."+ext)
		if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=1", "-metadata", "title=One", "-metadata", "artist=Band", "-metadata", "album=Rivers",
			"-metadata", "album_artist=The Band", "-metadata", "track=3/12", "-metadata", "disc=2/2", p).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
	}
	lib, _ := l.scan(nil)
	if len(lib.Files) != 5 {
		t.Fatalf("%+v", lib.Files)
	}
	for _, f := range lib.Files {
		if f.Album != "Rivers" || f.Of != "The Band" || f.Number != 3 || f.Disc != 2 {
			t.Errorf("%s: %q by %q, number %d of disc %d", f.Path, f.Album, f.Of, f.Number, f.Disc)
		}
	}
}

func TestOnAlbum(t *testing.T) {
	names := []string{"Morning", "Candle", "Schwanensee", "Thunder", "Velvet"}
	place := func(title string, n int, code string) match.Placed {
		return match.Placed{Song: match.Song{Title: title, Artists: []string{"Band"}, Seconds: 200 + float64(10*n), ISRC: code}, Place: n}
	}
	beside := []match.Placed{place("Morning", 1, ""), place("Candle", 2, ""), place("Thunder", 4, ""), place("Velvet", 5, "")}
	whole := func() []match.Placed { return beside }
	for _, c := range []struct {
		what   string
		change func(files []File) []File
		want   match.Placed
		found  bool
	}{
		{"another language", nil, place("Swan Lake", 3, "A"), true},
		{"one song is not in the library", func(f []File) []File { return f[:4] }, place("Swan Lake", 3, ""), true},
		{"it is not in the library", func(f []File) []File { return append(f[:2:2], f[3:]...) }, place("Swan Lake", 3, ""), false},
		{"too little of the album", func(f []File) []File { return f[1:4] }, place("Swan Lake", 3, ""), false},
		{"another album", func(f []File) []File {
			for i := range f {
				f[i].Album = "Rivers (Live)"
			}
			return f
		}, place("Swan Lake", 3, ""), false},
		{"another disc", func(f []File) []File {
			for i := range f {
				f[i].Disc = 2
			}
			return f
		}, place("Swan Lake", 3, ""), false},
		{"another length", func(f []File) []File { f[2].Seconds = 210; return f }, place("Swan Lake", 3, ""), false},
		{"another code", func(f []File) []File { f[2].ISRC = "B"; return f }, place("Swan Lake", 3, "A"), false},
		{"fetched for another song", func(f []File) []File { f[2].Spotify = "x"; return f }, place("Swan Lake", 3, ""), false},
		{"another version", func(f []File) []File { f[2].Title = "Schwanensee (Live)"; return f }, place("Swan Lake", 3, ""), false},
	} {
		var files []File
		for i, n := range names {
			files = append(files, File{Path: "Band/Rivers/" + n + ".flac", Title: n, Artists: []string{"Band"}, Album: "Rivers", Number: i + 1, Seconds: 210 + float64(10*i)})
		}
		if c.change != nil {
			files = c.change(files)
		}
		l := New(files)
		at, ok := l.OnAlbum("Rivers", "Band", 1, c.want, beside, whole)
		if ok != c.found || ok && at != "Band/Rivers/Schwanensee.flac" {
			t.Errorf("%s: %q %v", c.what, at, ok)
		}
		if ok {
			l.Remove(at)
			if at, ok := l.OnAlbum("Rivers", "Band", 1, c.want, beside, whole); ok {
				t.Errorf("%s: found %q after it was removed", c.what, at)
			}
		}
	}
}

// On an older edition another song of the album stands in this one's place, and
// the lists do not hold that song.
func TestOnAlbumOfAnotherEdition(t *testing.T) {
	place := func(title string, n int, seconds float64) match.Placed {
		return match.Placed{Song: match.Song{Title: title, Artists: []string{"Band"}, Seconds: seconds}, Place: n}
	}
	lists := []match.Placed{place("Morning", 1, 180), place("Candle", 2, 190), place("Velvet", 5, 240)}
	for _, c := range [][2]string{{"Swan Lake", "Ocean"}, {"Good Times", "Good Night"}, {"Love Song", "Love Story"}, {"Outro", "Intro"}, {"Falling", "Calling"}, {"Morning Light", "Morning Night"}} {
		want, other := c[0], c[1]
		var files []File
		for i, n := range []string{"Morning", "Candle", other, "Thunder", "Velvet"} {
			files = append(files, File{Path: n, Title: n, Artists: []string{"Band"}, Album: "Rivers", Number: i + 1, Seconds: []float64{180, 190, 211, 230, 240}[i]})
		}
		for what, whole := range map[string]func() []match.Placed{
			"the whole album": func() []match.Placed { return append(lists[:3:3], place(other, 4, 211)) },
			"no answer":       func() []match.Placed { return nil },
			"nobody to ask":   nil,
		} {
			for _, files := range [][]File{files, append(files[:3:3], files[4])} {
				if at, ok := New(files).OnAlbum("Rivers", "Band", 1, place(want, 3, 210), lists, whole); ok {
					t.Errorf("%s: %q counts as %s", what, at, want)
				}
			}
		}
	}
	// The place does count when the whole album agrees.
	var files []File
	for i, n := range []string{"Morning", "Candle", "Schwanensee", "Thunder", "Velvet"} {
		files = append(files, File{Path: n, Title: n, Artists: []string{"Band"}, Album: "Rivers", Number: i + 1, Seconds: []float64{180, 190, 210.2, 230, 240}[i]})
	}
	agrees := func() []match.Placed { return append(lists[:3:3], place("Thunder", 4, 230)) }
	// Two codes that differ say that these are two songs.
	for _, c := range [][2]string{{"Love Song", "Love Story"}, {"Falling", "Calling"}} {
		coded := slices.Clone(files)
		coded[2].Title, coded[2].ISRC = c[1], "B"
		want := place(c[0], 3, 210)
		want.ISRC = "A"
		if _, ok := New(coded).OnAlbum("Rivers", "Band", 1, want, lists, agrees); ok {
			t.Errorf("%s counts as %s", c[1], c[0])
		}
	}
	if at, ok := New(files).OnAlbum("Rivers", "Band", 1, place("Swan Lake", 3, 210), lists, agrees); !ok || at != "Schwanensee" {
		t.Errorf("found %q", at)
	}
	// Spotify's album may not hold the song of the older edition. Its length then
	// fits by chance, and not as well as those of the others do.
	files[2].Title, files[2].Seconds = "Ocean", 210.8
	if at, ok := New(files).OnAlbum("Rivers", "Band", 1, place("Swan Lake", 3, 210), lists, agrees); ok {
		t.Errorf("%q counts as Swan Lake", at)
	}
	for i := range files { // all are cut to whole seconds
		files[i].Seconds -= 0.8
	}
	files[2].Title = "Schwanensee"
	if at, ok := New(files).OnAlbum("Rivers", "Band", 1, place("Swan Lake", 3, 210.7), lists, agrees); !ok || at != "Schwanensee" {
		t.Errorf("cut lengths: found %q", at)
	}
}

// Two discs in one folder, without disc numbers in the files.
func TestOnAlbumOfTwoDiscs(t *testing.T) {
	var files []File
	var first []match.Placed
	for disc, names := range [][]string{{"Morning", "Candle", "Love Song", "Thunder", "Velvet"}, {"Compass", "Harbour", "Love Story", "Lantern", "Meadow"}} {
		for i, n := range names {
			seconds := float64(200 + 20*i + disc)
			if disc == 0 {
				first = append(first, match.Placed{Song: match.Song{Title: n, Artists: []string{"Band"}, Seconds: seconds}, Place: i + 1})
			}
			if n != "Love Song" {
				files = append(files, File{Path: n, Title: n, Artists: []string{"Band"}, Album: "Rivers", Number: i + 1, Seconds: seconds})
			}
		}
	}
	beside := slices.Delete(slices.Clone(first), 2, 3)
	if at, ok := New(files).OnAlbum("Rivers", "Band", 1, first[2], beside, func() []match.Placed { return beside }); ok {
		t.Errorf("%q counts as Love Song", at)
	}
	// Of the second disc only the song with the same number is there.
	files = slices.DeleteFunc(files, func(f File) bool { return int(f.Seconds)%2 == 1 && f.Title != "Love Story" })
	album := append(slices.Clone(beside), match.Placed{Song: match.Song{Title: "Love Story", Artists: []string{"Band"}, Seconds: 241}})
	if at, ok := New(files).OnAlbum("Rivers", "Band", 1, first[2], beside, func() []match.Placed { return album }); ok {
		t.Errorf("%q counts as Love Song, with one song of the second disc", at)
	}
}

// Where one title of an album is translated, others are too.
func TestOnAlbumOfTranslatedTitles(t *testing.T) {
	names := []string{"Morning", "Candle", "Swan Lake", "Thunder", "Velvet", "Nutcracker", "Compass", "Harbour"}
	files, songs := []File{}, []match.Placed{}
	for i, n := range names {
		songs = append(songs, match.Placed{Song: match.Song{Title: n, Artists: []string{"Band"}, Seconds: 200 + float64(10*i)}, Place: i + 1})
		if other := map[string]string{"Swan Lake": "Schwanensee", "Nutcracker": "Der Nussknacker"}[n]; other != "" {
			n = other
		}
		files = append(files, File{Path: n, Title: n, Artists: []string{"Band"}, Album: "Rivers", Number: i + 1, Seconds: 200 + float64(10*i)})
	}
	for i, want := range map[int]string{2: "Schwanensee", 5: "Der Nussknacker"} {
		others := slices.Delete(slices.Clone(songs), i, i+1)
		if at, ok := New(files).OnAlbum("Rivers", "Band", 1, songs[i], others, func() []match.Placed { return others }); !ok || at != want {
			t.Errorf("%s is %q", songs[i].Title, at)
		}
	}
	// The two may have changed places, which only their lengths can tell.
	files[2].Title, files[5].Title = files[5].Title, files[2].Title
	songs[2].Seconds, songs[5].Seconds, files[2].Seconds, files[5].Seconds = 220, 221, 221, 220
	for _, i := range []int{2, 5} {
		others := slices.Delete(slices.Clone(songs), i, i+1)
		if at, ok := New(files).OnAlbum("Rivers", "Band", 1, songs[i], others, func() []match.Placed { return others }); ok {
			t.Errorf("%s is %q after the change", songs[i].Title, at)
		}
	}
}

// Another unknown song of about the same length blocks the place only if it
// fits as well as the wanted one, and one of another disc only if the files do
// not say which disc they are of.
func TestOnAlbumBesideASongAsLong(t *testing.T) {
	const right = 210.0
	place := func(title string, n int, seconds float64) match.Placed {
		return match.Placed{Song: match.Song{Title: title, Artists: []string{"Band"}, Seconds: seconds}, Place: n}
	}
	known := []match.Placed{place("Morning", 1, 180), place("Candle", 2, 190), place("Thunder", 4, 230), place("Velvet", 5, 240)}
	for _, c := range []struct {
		what  string
		disc  int // of the files
		other match.Placed
		file  float64
		found bool
	}{
		{"a bonus song a little longer", 0, place("Compass", 6, 212), right, true},
		{"a bonus song as long", 0, place("Compass", 6, 210.5), right, false},
		{"a bonus song that fits better", 0, place("Compass", 6, 211), right + 1, false},
		{"a bonus song without a length", 0, place("Compass", 6, 0), right, false},
		{"another disc", 1, place("Compass", 0, right), right, true},
		{"another disc, files do not say", 0, place("Compass", 0, right), right, false},
		{"another disc, a little longer", 0, place("Compass", 0, 212.5), right, true},
		{"not quite as long", 1, place("Compass", 6, 300), right + 1.5, false},
	} {
		var files []File
		for i, n := range []string{"Morning", "Candle", "Schwanensee", "Thunder", "Velvet"} {
			files = append(files, File{Path: n, Title: n, Artists: []string{"Band"}, Album: "Rivers", Number: i + 1, Disc: c.disc, Seconds: []float64{180, 190, c.file, 230, 240}[i]})
		}
		at, ok := New(files).OnAlbum("Rivers", "Band", 1, place("Swan Lake", 3, right), known, func() []match.Placed { return append(known[:4:4], c.other) })
		if ok != c.found || ok && at != "Schwanensee" {
			t.Errorf("%s: %q %v", c.what, at, ok)
		}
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

// lock takes the right to a folder or file away until the test ends.
func (l *lab) lock(mode os.FileMode, names ...string) (unlock func()) {
	l.Helper()
	if os.Getuid() == 0 {
		l.Skip("root may read everything")
	}
	unlock = func() {
		for _, n := range names {
			os.Chmod(filepath.Join(l.root, n), 0o755)
		}
	}
	for _, n := range names {
		if err := os.Chmod(filepath.Join(l.root, n), mode); err != nil {
			l.Fatal(err)
		}
	}
	l.Cleanup(unlock)
	return unlock
}

// put writes songs under their own paths.
func (l *lab) put(names ...string) {
	for _, n := range names {
		l.write(filepath.Join(l.root, n), "")
	}
}

func TestScanLockedFolder(t *testing.T) {
	for name, mode := range map[string]os.FileMode{"closed": 0, "names only": 0o444} {
		t.Run(name, func(t *testing.T) {
			l := newLab(t)
			l.put("Band/Album/One.opus", "Band/Two.opus", "Other/Three.opus", "Bandit/Four.opus")
			l.scan(nil)
			unlock := l.lock(mode, "Band")
			for range 2 { // it must stay known for longer than one scan
				lib, _ := l.scan(nil)
				if len(lib.Files) != 4 || !l.finds(lib, "One") || !l.finds(lib, "Two") || !lib.Has("Band/Two.opus") || len(lib.Skipped) == 0 || !strings.Contains(lib.Skipped[0], "Band: permission denied") {
					t.Fatalf("%+v %q", lib.Files, lib.Skipped)
				}
				if !There(l.root, lib.Files) {
					t.Fatal("the disk counts as gone")
				}
			}
			// What went from a folder that can be read is gone.
			os.Remove(filepath.Join(l.root, "Other", "Three.opus"))
			if lib, _ := l.scan(nil); l.finds(lib, "Three") {
				t.Error("a removed song is still known")
			}
			unlock()
			os.Remove(filepath.Join(l.root, "Band", "Two.opus"))
			if lib, n := l.scan(nil); n != 0 || l.finds(lib, "Two") || !l.finds(lib, "One") || len(lib.Skipped) != 0 {
				t.Errorf("read %d: %+v %q", n, lib.Files, lib.Skipped)
			}
		})
	}
}

func TestScanNewLockedFolder(t *testing.T) {
	l := newLab(t)
	l.put("Band/One.opus", "Locked/Two.opus", "lost+found/x")
	l.lock(0, "Locked", "lost+found")
	lib, _ := l.scan(nil)
	if len(lib.Files) != 1 || len(lib.Skipped) != 1 || !strings.HasPrefix(lib.Skipped[0], "Locked:") || len(l.said) != 1 {
		t.Fatalf("%+v %q %q", lib.Files, lib.Skipped, l.said)
	}
}

func TestScanTooMuchIsLocked(t *testing.T) {
	l := newLab(t)
	l.New = true
	l.put("lost+found/x")
	l.lock(0, "lost+found")
	l.scan(nil) // a new disk
	os.Remove(l.memory)
	l.put("Locked/One.opus")
	unlock := l.lock(0, "Locked")
	l.scan(ErrClosed) // no song at all, but not a new library either
	unlock()

	var names []string
	for i := range aFew + 1 {
		n := fmt.Sprintf("Band %d", i)
		l.put(n+"/A.opus", n+"/B.opus", n+"/C.opus", n+"/D.opus")
		names = append(names, n)
	}
	unlock = l.lock(0, names...)
	l.scan(ErrClosed) // never seen, so they would be downloaded again
	unlock()
	l.scan(nil)
	l.lock(0, names...)
	l.scan(ErrClosed) // seen, but nearly all of them
}

func TestScanLockedRoot(t *testing.T) {
	l := newLab(t)
	l.songs("Song", 3, "")
	l.scan(nil)
	defer l.lock(0, ".")()
	l.scan(os.ErrPermission)
	if b, _ := os.ReadFile(l.memory); !strings.Contains(string(b), "Song 2") {
		t.Error("the songs are forgotten")
	}
}

func TestScanSystemFolders(t *testing.T) {
	l := newLab(t)
	l.put("#recycle/A.opus", "Band/@eaDir/B.opus/C.opus", "$Recycle.Bin/D.opus", "#snapshot/E.opus", "System Volume Information/F.opus",
		"$uicideband/One.opus", "#1 Band/Two.opus", "@tist/Three.opus", "Recycle/Four.opus", "Band/lost+found/Five.opus", "Band/Lost+Found/Six.opus")
	// An older version knew more songs in them than there are others.
	var old []File
	for i := range 40 {
		old = append(old, File{Path: fmt.Sprintf("#recycle/%d.opus", i), Title: "Old"})
	}
	if err := Save(l.memory, old); err != nil {
		t.Fatal(err)
	}
	if lib, _ := l.scan(nil); len(lib.Files) != 6 || l.finds(lib, "A") || l.finds(lib, "Old") {
		t.Fatalf("%+v", lib.Files)
	}
	// A folder named for thrown out songs is read whatever its name.
	lib, err := l.Removed(context.Background(), []string{filepath.Join(l.root, "#recycle")}, filepath.Join(l.state, "removed.json"))
	if err != nil || !l.finds(lib, "A") {
		t.Fatalf("%+v %v", lib, err)
	}
}

func TestRemovedLockedFolder(t *testing.T) {
	l := newLab(t)
	l.put("Band/One.opus", "Two.opus")
	for i := range 2 {
		lib, err := l.Removed(context.Background(), []string{l.root}, l.memory)
		if err != nil || !l.finds(lib, "One") || len(lib.Skipped) != i {
			t.Fatalf("%+v %v", lib, err)
		}
		l.lock(0, "Band")
	}
	if !strings.Contains(l.said[0], "its 1 songs") {
		t.Errorf("%q", l.said)
	}
}

func TestScanKeepsNamesItCannotReadAnew(t *testing.T) {
	l := newLab(t)
	l.songs("Good", 20, "")
	at := l.songs("Song", 1, "")[0]
	l.scan(nil)
	l.write(at, "away") // changed, and now the disk fails
	for range 2 {
		if lib, _ := l.scan(nil); !l.finds(lib, "Song 0") {
			t.Fatal("the song has no name any more")
		}
	}
	l.write(at, "junk, but fine")
	if lib, n := l.scan(nil); n != 1 || !l.finds(lib, "Song 0") {
		t.Fatalf("read %d", n)
	}
	// A scan that fails forgets nothing either.
	l.songs("Away", aFew+1, "away")
	os.Remove(at)
	l.scan(ErrUnread)
	if b, _ := os.ReadFile(l.memory); !strings.Contains(string(b), "Song 0") {
		t.Error("a failed scan forgot a song")
	}
}

// One answer that is no JSON must not stop the others, and one that is too
// long must not leave the scan waiting for ever.
func TestScanOddAnswers(t *testing.T) {
	l := newLab(t)
	l.songs("Good", 3, "")
	l.songs("Odd", 1, "odd")
	if lib, _ := l.scan(nil); !l.finds(lib, "Good 2") || len(lib.Skipped) != 1 {
		t.Fatalf("%+v %q", lib.Files, lib.Skipped)
	}
	l.songs("Long", 1, "long")
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if _, err := l.Library(ctx, l.root, l.memory); !errors.Is(err, bufio.ErrTooLong) || ctx.Err() != nil {
		t.Fatalf("%v", err)
	}
}

// A link can lead to songs that are seen elsewhere too, which would look like
// doubles, so only the root may be one.
func TestScanLinks(t *testing.T) {
	l := newLab(t)
	other := t.TempDir()
	l.put("Band/One.opus")
	l.write(filepath.Join(other, "Artist", "Album", "Two.opus"), "")
	for at, to := range map[string]string{
		"Album": filepath.Join(other, "Artist", "Album"), "Artist": filepath.Join(other, "Artist"), "Z": other, "One.opus": "Band/One.opus",
		"Two.opus": filepath.Join(other, "Artist", "Album", "Two.opus"), "self": l.root, "up": "..", "Same band": "Band", "gone": "nowhere", "me": "me",
	} {
		if err := os.Symlink(to, filepath.Join(l.root, at)); err != nil {
			t.Fatal(err)
		}
	}
	real := l.root
	t.Chdir(filepath.Dir(real))
	root := filepath.Join(other, "library")
	if err := os.Symlink(real, root); err != nil {
		t.Fatal(err)
	}
	for _, l.root = range []string{real, filepath.Base(real), root} {
		lib, _ := l.scan(nil)
		if len(lib.Files) != 1 || !l.finds(lib, "One") || !lib.Has("Band/One.opus") || len(lib.Skipped) != 0 || !There(l.root, lib.Files) {
			t.Errorf("%s: %+v %q", l.root, lib.Files, lib.Skipped)
		}
	}
	t.Chdir(real)
	l.root = "."
	if lib, _ := l.scan(nil); len(lib.Files) != 1 {
		t.Errorf("%+v", lib.Files)
	}
}

// A song that was never read is none to miss later.
func TestScanForgetsWhatItNeverRead(t *testing.T) {
	l := newLab(t)
	l.songs("Good", 20, "")
	l.scan(nil)
	away := l.songs("Away", 30, "away")
	l.scan(ErrUnread)
	for _, p := range away {
		os.Remove(p)
	}
	if lib, n := l.scan(nil); n != 0 || len(lib.Files) != 20 {
		t.Fatalf("read %d, %d songs", n, len(lib.Files))
	}
}

func TestScanSongsWithoutNamesAreNotKnown(t *testing.T) {
	l := newLab(t)
	l.songs("Good", 20, "")
	l.write(filepath.Join(l.root, "Odd", "Away.opus"), "away")
	l.scan(nil)
	l.lock(0, "Odd")
	l.said = nil
	if l.scan(nil); len(l.said) != 1 || !strings.Contains(l.said[0], "not known") {
		t.Errorf("%q", l.said)
	}
}

// One folder that gives out only names is one folder, however many it holds.
func TestScanFolderOfLockedFolders(t *testing.T) {
	l := newLab(t)
	l.put("Band/One.opus")
	for i := range 2 * aFew {
		l.put(fmt.Sprintf("Locked/%d/Song.opus", i))
	}
	defer l.lock(0o444, "Locked")()
	if lib, _ := l.scan(nil); len(lib.Files) != 1 || len(lib.Skipped) != 1 {
		t.Fatalf("%+v %q", lib.Files, lib.Skipped)
	}
}

func TestDamagedMemoryStays(t *testing.T) {
	l := newLab(t)
	l.songs("Song", 1, "")
	l.write(l.memory, `[{"path": "half`)
	if _, err := l.Library(context.Background(), l.root, l.memory); err == nil || !strings.Contains(err.Error(), "delete it") {
		t.Errorf("%v", err)
	}
	if _, err := l.Removed(context.Background(), []string{l.root}, l.memory); err == nil || !strings.Contains(err.Error(), "backup") {
		t.Errorf("%v", err)
	}
	if b, _ := os.ReadFile(l.memory); string(b) != `[{"path": "half` {
		t.Errorf("it holds %q now", b)
	}
}

// Some disks refuse to change permissions.
func TestReplaceWithoutChmod(t *testing.T) {
	defer func(was func(*os.File, os.FileMode) error) { chmod = was }(chmod)
	chmod = func(*os.File, os.FileMode) error { return os.ErrPermission }
	at := filepath.Join(t.TempDir(), "file")
	if err := Replace(at, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(at); string(b) != "new" {
		t.Errorf("it holds %q", b)
	}
}

// TestReaderOddFiles runs the real scan.py like TestReader.
func TestReaderOddFiles(t *testing.T) {
	if exec.Command("python3", "-c", "import mutagen").Run() != nil || exec.Command("ffmpeg", "-version").Run() != nil || os.Getuid() == 0 {
		t.Skip("needs mutagen and ffmpeg, and not to be root")
	}
	l := newLab(t)
	l.Reader, _ = filepath.Abs("../../helper/scan.py")
	for i := range 20 {
		l.write(filepath.Join(l.root, fmt.Sprintf("junk %d.mp3", i)), "junk")
	}
	make := func(name, title string) string {
		p := filepath.Join(l.root, name)
		if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=1", "-metadata", "title="+title, "-metadata", "artist=Band", p).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		return p
	}
	make("one.wma", "One")
	if b, err := exec.Command("python3", "-c", `import sys; from mutagen.oggopus import OggOpus
s = OggOpus(sys.argv[1]); s["title"] = "x" * 5000000; s.save()`, make("long.opus", "Long")).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	locked := make("locked.opus", "Locked")
	os.Chmod(locked, 0)
	lib, _ := l.scan(nil)
	if !l.finds(lib, "One") || len(lib.Files) != 23 || len(lib.Skipped) != 1 || !strings.Contains(lib.Skipped[0], "21 songs, such as locked.opus") {
		t.Fatalf("%q", lib.Skipped)
	}
}

// Songs without names in a locked lost+found are nothing to tell the owner of.
func TestScanLockedLostAndFound(t *testing.T) {
	l := newLab(t)
	l.write(filepath.Join(l.root, lost, "Junk.opus"), "junk")
	l.scan(nil)
	l.lock(0, lost)
	l.scan(ErrShrunk)
}

// A folder of thrown out songs that gives out only names must stop the sync,
// or its songs would come back.
func TestRemovedNamesOnly(t *testing.T) {
	for _, song := range []string{"One.opus", "Band/One.opus"} {
		l := newLab(t)
		l.put(song)
		unlock := l.lock(0o444, ".")
		_, err := l.Removed(context.Background(), []string{l.root}, l.memory)
		if unlock(); !errors.Is(err, os.ErrPermission) {
			t.Errorf("%s: %v", song, err)
		}
	}
}
