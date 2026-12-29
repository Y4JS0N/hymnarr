package playlist

import (
	"errors"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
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
	n := l.brainz(brainz.Recording{ID: "rec", Codes: []string{"AABBB2600001"}}, nil)
	l.site.songs[0].ISRC = "AABBB2600001"
	l.run(t, nil)
	for _, f := range [][3]string{{"Band/Album/01 Eins.mp3", "rec", ""}, {"Band/Album/01 Eins.flac", "", "AABBB2600001"}} {
		at(f[0], f[1], f[2])
		if _, c := l.run(t, nil); c.Here != 1 || l.State.Lists[0].Songs[0].Path != f[0] {
			t.Errorf("%s: %+v %+v", f[0], c, l.State.Lists[0].Songs[0])
		}
	}
	l.Library = library.New(nil) // now someone removed it
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 || *n != 1 {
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
			if known == nil || len(known.Codes) != map[string]int{"": 2, "a": 1}[c.want] {
				t.Errorf("%s: %+v", c.what, known)
			}
		}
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
