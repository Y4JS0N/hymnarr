package playlist

import (
	"context"
	"errors"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
)

// brainz stands in for MusicBrainz and counts the questions.
func (l *lab) brainz(r brainz.Recording, err error) *int {
	n := 0
	l.Recording = func(context.Context, match.Song) (brainz.Recording, error) { n++; return r, err }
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
