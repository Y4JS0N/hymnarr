package playlist

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/library"
)

// A playlist that was dropped keeps its file, which follows songs that were
// moved or replaced.
func TestADroppedPlaylistFollowsItsSongs(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"), song("c", "Three"))
	l.Library = library.New([]library.File{file("Band/1.mp3", "One"), file("Band/2.mp3", "Two"), file("Band/3.mp3", "Three")})
	l.run(t, nil)
	dir := t.TempDir()
	path := filepath.Join(dir, "My List.m3u")
	check := func(what, want string) {
		t.Helper()
		if err := l.Write(dir, ".."); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Errorf("%s:\n%s\nwant\n%s", what, b, want)
		}
	}
	const one, two, three = "#EXTINF:200,Band - One\n", "#EXTINF:200,Band - Two\n", "#EXTINF:200,Band - Three\n"
	before := header + mark + one + "../Band/1.mp3\n" + two + "../Band/2.mp3\n" + three + "../Band/3.mp3\n"
	check("kept in step", before)
	l.State.Lists[0].Off = true
	l.State.Lists[0].Songs[2].Known = &Known{Recording: brainz.Recording{ID: "rec"}}
	moved := file("Band/3 - Drei.flac", "Drei")
	moved.Recording = "rec"
	l.Library = library.New([]library.File{file("Band/1 - One.flac", "One"), moved})
	sync := func() {
		t.Helper()
		if _, err := l.Run(t.Context(), l.State.Active()); err != nil {
			t.Fatal(err)
		}
	}
	l.site.asked, l.site.reads = nil, 0
	sync()
	check("dropped", header+mark+one+"../Band/1 - One.flac\n"+three+"../Band/3 - Drei.flac\n")
	if len(l.site.asked) > 0 || l.site.reads > 0 {
		t.Errorf("asked for %q and read %d links", l.site.asked, l.site.reads)
	}
	// A song that comes back is on it again.
	l.Library = library.New([]library.File{file("Band/1 - One.flac", "One"), moved, file("Band/2.opus", "Two")})
	sync()
	check("came back", header+mark+one+"../Band/1 - One.flac\n"+two+"../Band/2.opus\n"+three+"../Band/3 - Drei.flac\n")

	// A file that a person changed or deleted is left alone, also with TakeOver.
	l.TakeOver = true
	if err := os.WriteFile(path, []byte(header+"../mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("changed by a person", header+"../mine\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("deleted", "")
}
