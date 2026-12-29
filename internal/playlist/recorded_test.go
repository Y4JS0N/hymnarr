package playlist

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// brainz stands in for MusicBrainz and counts the questions.
func (l *lab) brainz(r brainz.Recording, err error) *int {
	n := 0
	l.Recording = func(match.Song) (brainz.Recording, error) { n++; return r, err }
	return &n
}

func TestARecordingUnderAnotherNameIsNotFetched(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Uno"))
	other := file("Band/Eins.mp3", "Eins")
	other.Artists, other.Recording = []string{"Die Band"}, "rec"
	l.Library = library.New([]library.File{file("Band/One.mp3", "One"), other})
	n := l.brainz(brainz.Recording{ID: "rec"}, nil)
	if asked, c := l.run(t, nil); asked != "" || c.Here != 2 || *n != 1 {
		t.Fatalf("fetched %q, %+v, %d questions", asked, c, *n)
	}
	if x := l.State.Lists[0].Songs[1]; x.State != Here || x.Path != "Band/Eins.mp3" {
		t.Fatalf("%+v", x)
	}
	// It is not asked about again.
	if l.run(t, nil); *n != 1 {
		t.Fatalf("%d questions", *n)
	}
}

// Lidarr renames files and replaces them by better ones, which only have a code.
func TestARecordingIsFoundAgainAfterAMove(t *testing.T) {
	l := newLab(t, song("b", "Uno"))
	at := func(path, id, code string) {
		f := file(path, "Eins")
		f.Recording, f.ISRC = id, code
		l.Library = library.New([]library.File{f})
	}
	at("Band/Eins.mp3", "rec", "")
	n := l.brainz(brainz.Recording{ID: "rec", Codes: []string{"AABBB2600001", "AABBB2600002"}}, nil)
	l.site.songs[0].ISRC = "AABBB2600001"
	l.run(t, nil)
	for _, f := range [][3]string{{"Band/Album/01 Eins.mp3", "rec", ""}, {"Band/Album/01 Eins.flac", "", "AABBB2600001"}, {"Band/Album/01 Eins.opus", "", "AABBB2600002"}} {
		at(f[0], f[1], f[2])
		if _, c := l.run(t, nil); c.Here != 1 || l.State.Lists[0].Songs[0].Path != f[0] {
			t.Errorf("%s: %+v %+v", f[0], c, l.State.Lists[0].Songs[0])
		}
	}
	l.Library = library.New(nil) // now someone removed it
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 || *n != 3 {
		t.Errorf("asked for %q: %+v, %d questions", asked, c, *n)
	}
}

// Some codes belong to two recordings.
func TestASharedCodeIsConfirmed(t *testing.T) {
	const own, other = "AABBB2600001", "AABBB2600002"
	for _, c := range []struct {
		what string
		says brainz.Recording // about the other code
		err  error
		want string
	}{
		{"only this recording has it", brainz.Recording{ID: "one"}, nil, ""},
		{"two recordings have it", brainz.Recording{}, nil, "a"},
		{"no answer", brainz.Recording{}, brainz.ErrAway, "a"},
	} {
		for _, thrown := range []bool{false, true} {
			x := song("a", "Calling")
			x.ISRC = own
			l := newLab(t, x)
			f := file("Band/Falling.mp3", "Falling")
			f.ISRC = other
			if lib := library.New([]library.File{f}); thrown {
				l.Removed = lib
			} else {
				l.Library = lib
			}
			l.Recording = func(want match.Song) (brainz.Recording, error) {
				if want.ISRC == own {
					return brainz.Recording{ID: "one", Codes: []string{own, other}}, nil
				}
				return c.says, c.err
			}
			if asked, _ := l.run(t, nil); asked != c.want {
				t.Errorf("%s, thrown out %v: asked for %q", c.what, thrown, asked)
			}
			known := l.State.Lists[0].Songs[0].Known
			if known == nil || len(known.Sure) != map[string]int{"": 2, "a": 1}[c.want] {
				t.Errorf("%s: %+v", c.what, known)
			}
		}
	}
}

// A closer file with a shared code does not hide the right one.
func TestAnotherFileMayBeTheRecording(t *testing.T) {
	const own, shared, second = "AABBB2600001", "AABBB2600002", "AABBB2600003"
	for _, thrown := range []bool{false, true} {
		x := song("a", "Calling")
		x.ISRC = own
		l := newLab(t, x)
		wrong, right := file("Band/Falling.mp3", "Falling"), file("Band/Der Ruf.mp3", "Der Ruf")
		wrong.ISRC, right.ISRC, right.Seconds = shared, second, 201
		if lib := library.New([]library.File{wrong, right}); thrown {
			l.Removed = lib
		} else {
			l.Library = lib
		}
		n := 0
		l.Recording = func(want match.Song) (brainz.Recording, error) {
			if n++; want.ISRC == shared {
				return brainz.Recording{}, nil
			}
			return brainz.Recording{ID: "one", Codes: []string{own, shared, second}}, nil
		}
		for range 2 { // the second run asks nothing
			if asked, _ := l.run(t, nil); asked != "" || n != 3 || !thrown && l.State.Lists[0].Songs[0].Path != "Band/Der Ruf.mp3" {
				t.Errorf("thrown out %v: asked for %q after %d questions, %+v", thrown, asked, n, l.State.Lists[0].Songs[0])
			}
		}
	}
}

// MusicBrainz makes one recording of two, and then the file is replaced.
func TestAMergedRecordingIsStillKnown(t *testing.T) {
	for _, f := range []library.File{{Recording: "two"}, {ISRC: "AABBB2600002"}} {
		x := song("a", "Uno")
		x.ISRC = "AABBB2600001"
		l := newLab(t, x)
		old := file("Band/Eins.mp3", "Eins")
		old.Recording = "one"
		l.Library = library.New([]library.File{old})
		codes := []string{"AABBB2600001", "AABBB2600002"}
		l.brainz(brainz.Recording{ID: "one", Codes: codes}, nil)
		l.run(t, nil)
		l.brainz(brainz.Recording{ID: "two", Codes: codes}, nil)
		f.Path, f.Title, f.Artists, f.Seconds = "Band/Eins.flac", "Eins", old.Artists, old.Seconds
		l.Library = library.New([]library.File{f})
		if asked, c := l.run(t, nil); asked != "" || c.Here != 1 {
			t.Errorf("%+v: asked for %q, %+v", f, asked, c)
		}
	}
}

// While MusicBrainz is away a replaced file is not known, but later it is.
func TestAReplacedFileIsKnownLater(t *testing.T) {
	x := song("a", "Uno")
	x.ISRC = "AABBB2600001"
	l := newLab(t, x)
	f := file("Band/Eins.mp3", "Eins")
	f.Recording = "one"
	l.Library = library.New([]library.File{f})
	answer := brainz.Recording{ID: "one", Codes: []string{"AABBB2600001", "AABBB2600002"}}
	l.brainz(answer, nil)
	l.run(t, nil)
	f.Path, f.Recording, f.ISRC = "Band/Eins.flac", "", "AABBB2600002"
	l.Library = library.New([]library.File{f})
	l.brainz(brainz.Recording{}, brainz.ErrAway)
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 {
		t.Errorf("away: asked for %q, %+v", asked, c)
	}
	l.brainz(answer, nil)
	if asked, c := l.run(t, nil); asked != "" || c.Here != 1 {
		t.Errorf("back: asked for %q, %+v", asked, c)
	}
}

func TestAThrownOutRecordingStaysAway(t *testing.T) {
	l := newLab(t, song("a", "Uno"))
	old := file("trash/Eins.mp3", "Eins")
	old.Recording = "rec"
	l.Removed = library.New([]library.File{old})
	l.brainz(brainz.Recording{ID: "rec"}, nil)
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 {
		t.Fatalf("fetched %q, %+v", asked, c)
	}
	again := l.State.Lists[0].Songs[0] // "Retry" does not mean that it is wanted back
	again.State, again.Soon = NoMatch, true
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 {
		t.Fatalf("tried again: fetched %q, %+v", asked, c)
	}
	l.State.Lists[0].Songs[0].Want = true // but a person can have it back
	if asked, _ := l.run(t, nil); asked != "a" {
		t.Fatalf("fetched %q", asked)
	}
}

func TestDownloadsGoOnWithoutMusicBrainz(t *testing.T) {
	remix := song("c", "Three")
	remix.Link = "https://soundcloud.com/x/three"
	l := newLab(t, song("a", "One"), song("b", "Two"), remix)
	n := l.brainz(brainz.Recording{}, brainz.ErrAway)
	if asked, c := l.run(t, nil); asked != "a b c" || c.Got != 3 || *n != 2 {
		t.Fatalf("fetched %q, %+v, %d questions", asked, c, *n)
	}
	for _, x := range l.State.Lists[0].Songs {
		if x.Error != "" {
			t.Errorf("%s: %s", x.Title, x.Error)
		}
	}
	l = newLab(t, song("a", "One"))
	l.brainz(brainz.Recording{ID: "rec"}, nil)
	if l.run(t, nil); l.State.Lists[0].Songs[0].Recording != "rec" {
		t.Error("the download does not know its recording")
	}
	l = newLab(t, song("a", "One"))
	l.brainz(brainz.Recording{}, errors.New("odd"))
	if asked, _ := l.run(t, nil); asked != "a" {
		t.Fatalf("fetched %q", asked)
	}
}

// If it does not answer while the file is gone, the next run asks again.
func TestAMergedRecordingIsAskedForUntilItIsKnown(t *testing.T) {
	x := song("a", "Uno")
	x.ISRC = "AABBB2600001"
	l := newLab(t, x)
	f := file("Band/Eins.mp3", "Eins")
	f.Recording = "one"
	l.Library = library.New([]library.File{f})
	l.brainz(brainz.Recording{ID: "one"}, nil)
	l.run(t, nil)
	f.Path, f.Recording = "Band/Eins.flac", "two"
	l.Library = library.New([]library.File{f})
	for _, away := range []error{brainz.ErrAway, errors.New("busy")} {
		l.brainz(brainz.Recording{}, away)
		if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 {
			t.Errorf("%v: asked for %q, %+v", away, asked, c)
		}
	}
	l.brainz(brainz.Recording{ID: "two"}, nil)
	if asked, c := l.run(t, nil); asked != "" || c.Here != 1 {
		t.Errorf("back: asked for %q, %+v", asked, c)
	}
	// Once it has answered, a removed song is not asked about any more.
	l.Library = library.New(nil)
	n := l.brainz(brainz.Recording{ID: "two"}, nil)
	l.run(t, nil)
	if _, c := l.run(t, nil); c.Gone != 1 || *n != 1 {
		t.Errorf("%+v after %d questions", c, *n)
	}
}

// Hundreds of files can go at once, and it takes a second to ask about each. What
// a person wants meanwhile counts.
func TestNotesAreReadWhileManySongsAreLookedFor(t *testing.T) {
	var songs []upload.Track
	var files []library.File
	for i := range 5 {
		x := song(fmt.Sprint(i), fmt.Sprintf("Uno %d", i))
		x.ISRC = fmt.Sprintf("AABBB260000%d", i)
		songs = append(songs, x)
		f := file(fmt.Sprintf("Band/%d.mp3", i), fmt.Sprintf("Eins %d", i))
		f.Recording = x.ISRC
		files = append(files, f)
	}
	l := newLab(t, songs...)
	l.Library = library.New(files)
	n := 0
	l.Recording = func(m match.Song) (brainz.Recording, error) { n++; return brainz.Recording{ID: m.ISRC}, nil }
	if _, c := l.run(t, nil); c.Here != 5 {
		t.Fatalf("%+v", c)
	}
	l.Library, n = library.New(nil), 0
	looks := 0
	l.Between = func(doing string) bool {
		if strings.HasPrefix(doing, "look for ") {
			if looks++; looks == 2 {
				l.do(t, Ask{Do: Bring, Song: "1"}, true)
			}
		}
		return false
	}
	asked, c := l.run(t, nil)
	if looks != 5 || asked != "1" || c.Gone != 4 || c.Got != 1 {
		t.Errorf("%d looks, asked for %q, %+v", looks, asked, c)
	}
}

// "Retry" on a song that turns out to be thrown out must not leave a mark that
// makes every start a full run.
func TestAThrownOutSongIsNotWaitedFor(t *testing.T) {
	l := newLab(t, song("a", "Uno"))
	l.Removed = library.New([]library.File{file("trash/Uno.mp3", "Uno")})
	l.run(t, nil)
	x := l.State.Lists[0].Songs[0]
	x.State, x.Soon = NoMatch, true
	if _, c := l.run(t, nil); c.Gone != 1 || x.Soon || l.State.Waits() {
		t.Errorf("%+v, %+v", c, x)
	}
	old := newLab(t, song("a", "Uno"))
	old.Library = library.New([]library.File{file("trash/Uno.mp3", "Uno")})
	old.run(t, nil)
	old.Library = library.New(nil)
	x = old.State.Lists[0].Songs[0]
	x.State, x.Soon = Gone, true // as 0.1.11 left it
	if _, c := old.run(t, nil); c.Gone != 1 || old.State.Waits() {
		t.Errorf("an old mark: %+v, %+v", c, x)
	}
	// Only MusicBrainz knows that this one was thrown out.
	known := newLab(t, song("a", "Uno"))
	f := file("trash/Eins.mp3", "Eins")
	f.Recording = "rec"
	known.Removed = library.New([]library.File{f})
	known.brainz(brainz.Recording{ID: "rec"}, nil)
	known.run(t, nil)
	x = known.State.Lists[0].Songs[0]
	x.Soon = true
	if asked, c := known.run(t, nil); asked != "" || c.Gone != 1 || known.State.Waits() {
		t.Errorf("known by its recording: asked for %q, %+v, %+v", asked, c, x)
	}
}

// Dropping one link meanwhile must not lose the song for another one.
func TestALinkDroppedWhileItsSongIsLookedFor(t *testing.T) {
	const a, b = "https://open.spotify.com/playlist/0123456789abcdefABCDEF", "https://open.spotify.com/playlist/ABCDEF0123456789abcdef"
	x := song("a", "Uno")
	x.ISRC = "AABBB2600001"
	l := newLab(t, x)
	f := file("Band/Eins.mp3", "Eins")
	f.Recording = "one"
	l.Library = library.New([]library.File{f})
	l.brainz(brainz.Recording{ID: "one"}, nil)
	both := []Source{{Link: a}, {Link: b}}
	if _, err := l.Run(context.Background(), both); err != nil {
		t.Fatal(err)
	}
	f.Path, f.Recording = "Band/Eins.flac", "two"
	l.Library = library.New([]library.File{f})
	l.brainz(brainz.Recording{ID: "two"}, nil)
	l.Between = func(doing string) bool {
		if strings.HasPrefix(doing, "look for ") {
			l.Between = nil
			l.do(t, Ask{Do: Drop, Link: a}, false)
		}
		return false
	}
	if _, err := l.Run(context.Background(), both); err != nil {
		t.Fatal(err)
	}
	if x := l.State.Lists[1].Songs[0]; l.Between != nil || x.State != Here || x.Path != f.Path {
		t.Errorf("on the other list: %+v", x)
	}
}
