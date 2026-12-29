package library

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/match"
)

func TestRecorded(t *testing.T) {
	want := match.Song{Title: "Gruppa krovi", Artists: []string{"Kino"}, Seconds: 285}
	codes := []string{"AABBB2600001", "AABBB2600002"}
	good := File{Path: "a.mp3", Title: "Группа крови", Artists: []string{"Кино"}, Seconds: 286, Recording: "one"}
	for _, c := range []struct {
		what   string
		change func(f *File)
		found  bool
	}{
		{"the id", func(f *File) {}, true},
		{"another code", func(f *File) { f.Recording, f.ISRC = "", "aabbb2600002" }, true},
		{"one of its codes", func(f *File) { f.Recording, f.ISRC = "", "XXYYY2600009;AABBB2600002" }, true},
		{"another code but another recording", func(f *File) { f.Recording, f.ISRC = "two", "AABBB2600002" }, false},
		{"another code and not quite as long", func(f *File) { f.Recording, f.ISRC, f.Seconds = "", "AABBB2600002", 288 }, false},
		{"nothing known", func(f *File) { f.Recording = "" }, false},
		{"another recording", func(f *File) { f.Recording = "two" }, false},
		{"another version", func(f *File) { f.Title += " (Live)" }, false},
		{"another length", func(f *File) { f.Seconds = 292 }, false},
		{"no length", func(f *File) { f.Seconds = 0 }, false},
	} {
		f := good
		c.change(&f)
		if _, _, ok := New([]File{f}).Recorded(want, "one", codes); ok != c.found {
			t.Errorf("%s: %v", c.what, ok)
		}
	}
	// The closest one is taken, and none that is gone.
	near := good
	near.Path, near.Seconds = "b.mp3", 285
	l := New([]File{good, near})
	if at, _, _ := l.Recorded(want, "one", nil); at != "b.mp3" {
		t.Error(at)
	}
	// The id goes before a code, even if the other file is closer.
	coded := File{Path: "c.mp3", Title: "Falling", Artists: []string{"Band"}, Seconds: 285, ISRC: "AABBB2600002"}
	if at, code, _ := New([]File{coded, good}).Recorded(want, "one", codes); at != "a.mp3" || code != "" {
		t.Error(at, code)
	}
	if at, code, _ := New([]File{coded}).Recorded(want, "one", codes); at != "c.mp3" || code != "AABBB2600002" {
		t.Error(at, code)
	}
	l.Remove("b.mp3")
	if at, _, _ := l.Recorded(want, "one", nil); at != "a.mp3" {
		t.Error(at)
	}
}

// TestReaderRecording runs the real scan.py on the tags Picard and Lidarr write.
func TestReaderRecording(t *testing.T) {
	if exec.Command("python3", "-c", "import mutagen").Run() != nil || exec.Command("ffmpeg", "-version").Run() != nil {
		t.Skip("needs mutagen and ffmpeg")
	}
	l := newLab(t)
	l.Reader, _ = filepath.Abs("../../helper/scan.py")
	const write = `
import sys, mutagen
from mutagen.id3 import UFID, TXXX
song = mutagen.File(sys.argv[1])
if song.tags is None:
    song.add_tags()
kind = sys.argv[1].rsplit(".", 1)[1]
if kind == "mp3":
    song.tags.add(UFID(owner="http://musicbrainz.org", data=b"rec-1"))
    song.tags.add(TXXX(encoding=3, desc="ISRC", text=["AABBB2600001"]))
elif kind == "m4a":
    song["----:com.apple.iTunes:MusicBrainz Track Id"] = [b"rec-1"]
    song["----:com.apple.iTunes:ISRC"] = [b"AABBB2600001"]
elif kind == "wma":
    song["MusicBrainz/Track Id"], song["WM/ISRC"] = "rec-1", "AABBB2600001"
else:
    song["MUSICBRAINZ_TRACKID"], song["ISRC"] = "rec-1", "AABBB2600001"
song.save()
`
	kinds := []string{"opus", "mp3", "m4a", "flac", "wma"}
	for _, ext := range kinds {
		p := filepath.Join(l.root, "song."+ext)
		if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=1", "-metadata", "title=One", p).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		if b, err := exec.Command("python3", "-c", write, p).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
	}
	lib, _ := l.scan(nil)
	if len(lib.Files) != len(kinds) {
		t.Fatalf("%+v", lib.Files)
	}
	for _, f := range lib.Files {
		if f.Recording != "rec-1" || f.ISRC != "AABBB2600001" {
			t.Errorf("%s: recording %q, code %q", f.Path, f.Recording, f.ISRC)
		}
	}
}
