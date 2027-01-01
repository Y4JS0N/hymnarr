package playlist

import (
	"context"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// What an older version put together is compared again, once.
func TestOldPairsAreComparedAgain(t *testing.T) {
	track := func(id, title string) upload.Track {
		return upload.Track{Sure: true, Track: spotify.Track{ID: id, Title: title, Artists: []string{"Band"}, Seconds: 200}}
	}
	lib := library.New([]library.File{
		{Path: "live", Title: "Live", Artists: []string{"Band"}, Seconds: 200},
		{Path: "one", Title: "One", Artists: []string{"Band"}, Seconds: 200},
		{Path: "odd", Title: "Nothing Alike", Artists: []string{"Else"}, Seconds: 200, Spotify: "d"},
	})
	now := time.Now()
	pair := func(t upload.Track, path string) *Song { return &Song{Track: t, State: Here, Path: path} }
	wrong, right := pair(track("a", "Band - Live"), "live"), pair(track("b", "One"), "one")
	wrong.Title = "One (Live)"
	mine, byID := pair(track("c", "Some Words"), "odd"), pair(track("d", "Other Words"), "odd")
	mine.Filed = now
	s := &Syncer{State: &State{Fetched: map[string]bool{"a": true, "b": true, "c": true, "d": true}, Lists: []*List{{Songs: []*Song{wrong, right, mine, byID}}}},
		Library: lib, Now: time.Now, Say: t.Logf, Save: func() error { return nil }}
	s.recall()
	for _, x := range s.State.Lists[0].Songs {
		s.look(x)
		if x.Strange != (x == wrong) || x.State != Here || x.Rules != match.Rules {
			t.Errorf("%s: strange %v, state %q, rules %d", x.Title, x.Strange, x.State, x.Rules)
		}
	}
	if _, err := s.Do(context.Background(), Ask{Do: Same, Song: "b"}); err == nil {
		t.Error("a settled song was settled again")
	}
	old := *wrong
	if again, err := s.Do(context.Background(), Ask{Do: Same, Song: "a"}); err != nil || again || wrong.Strange {
		t.Fatalf("the same song: %v %v %v", again, err, wrong.Strange)
	}
	wrong.Rules = 0 // the next time the rules change
	if s.look(wrong); wrong.Strange {
		t.Error("a person is asked twice about one file")
	}
	*wrong = old
	if again, err := s.Do(context.Background(), Ask{Do: Other, Song: "a"}); err != nil || !again {
		t.Fatalf("another song: %v %v", again, err)
	}
	if s.look(wrong); wrong.State != "" || !wrong.Want || wrong.Strange {
		t.Errorf("the right song is not fetched: %+v", wrong)
	}
}

// strangers is a lab with "One (Live)" under two ids, both taken for the studio file.
func strangers(t *testing.T) (s *Syncer, a, b *Song) {
	make := func(id string) *Song {
		return &Song{Track: upload.Track{Sure: true, Track: spotify.Track{ID: id, Title: "One (Live)", Artists: []string{"Band"}, Seconds: 200}}, State: Here, Path: "one"}
	}
	a, b = make("a"), make("b")
	s = &Syncer{State: &State{Fetched: map[string]bool{"a": true, "b": true}, Lists: []*List{{Songs: []*Song{a}}, {Songs: []*Song{b}}}},
		Library: library.New([]library.File{{Path: "one", Title: "One", Artists: []string{"Band"}, Seconds: 200}}),
		Now:     time.Now, Say: t.Logf, Save: func() error { return nil }}
	s.recall()
	s.look(a)
	s.look(b)
	if !a.Strange || !b.Strange {
		t.Fatalf("strange: %v %v", a.Strange, b.Strange)
	}
	return s, a, b
}

// A file a person turned down does not come back through the same song under another id.
func TestARefusedFileStaysRefused(t *testing.T) {
	s, a, b := strangers(t)
	if _, err := s.Do(context.Background(), Ask{Do: Other, Song: "a"}); err != nil {
		t.Fatal(err)
	}
	if s.look(a); a.State != "" || !a.Want {
		t.Errorf("the refused file is taken again: %+v", a)
	}
	a.Recording, b.Recording = "r", "r"
	if want := a.names(); s.same(a, want, "r") {
		t.Errorf("MusicBrainz brings the refused file back: %+v", a)
	}
	// Another id that shares the file shares the doubt.
	c := *b
	c.ID, c.State, c.Path, c.Strange = "c", "", "", false
	if s.look(&c); c.Path != "one" || !c.Strange {
		t.Errorf("the third id: %q, strange %v", c.Path, c.Strange)
	}
}

// Without an answer nobody can say that a song does not fit.
func TestNoAnswerIsNoDoubt(t *testing.T) {
	var songs []*Song
	var files []library.File
	for i, n := range []string{"Ocean Floor", "Winter Sun", "Long Way Home", "Little Bird", "Paper Moon"} {
		x := &Song{Track: upload.Track{Sure: true, Track: spotify.Track{ID: n, Title: n, Artists: []string{"Band"}, Album: "Rivers", AlbumArtist: "Band", Number: i + 1, Disc: 1, Seconds: 200 + float64(10*i)}}, State: Here, Path: n}
		songs = append(songs, x)
		files = append(files, library.File{Path: n, Title: n, Artists: []string{"Band"}, Album: "Rivers", Number: i + 1, Seconds: x.Seconds})
	}
	files[1].Title = "Зимнее солнце"
	away := true
	s := &Syncer{State: &State{Fetched: map[string]bool{}, Lists: []*List{{Songs: songs}}}, Library: library.New(files), Now: time.Now, Say: t.Logf, Save: func() error { return nil }}
	s.Album = func(spotify.Track) (all []spotify.Track, err error) {
		if away {
			return nil, context.DeadlineExceeded
		}
		for _, x := range songs {
			all = append(all, x.Track.Track)
		}
		return all, nil
	}
	s.recall()
	for _, x := range songs {
		x.Beside = nil
	}
	x := songs[1]
	if s.look(x); x.Strange || x.Rules == match.Rules {
		t.Errorf("no answer: strange %v, rules %d", x.Strange, x.Rules)
	}
	away = false
	if s.look(x); x.Strange || x.Rules != match.Rules {
		t.Errorf("an answer: strange %v, rules %d", x.Strange, x.Rules)
	}
}

// The doubt is about one file and ends with it.
func TestTheDoubtGoesWithTheFile(t *testing.T) {
	s, a, b := strangers(t)
	s.Library.Remove("one")
	s.look(a)
	s.look(b)
	if a.State != Gone || a.Strange || b.Strange {
		t.Errorf("%q, strange: %v %v", a.State, a.Strange, b.Strange)
	}
}

// A dropped link is never compared, so its pair is no proof for a new song.
func TestATwinIsComparedFirst(t *testing.T) {
	s, a, b := strangers(t)
	s.State.Lists[0].Off = true
	a.Rules, a.Strange = 0, false
	b.State, b.Path, b.Rules, b.Strange = "", "", 0, false
	if s.look(b); b.Path != "one" || !b.Strange {
		t.Errorf("%q, strange %v", b.Path, b.Strange)
	}
}

// Only the file that was there is refused, not the right one in its place.
func TestTheRightFileUnderTheRefusedName(t *testing.T) {
	s, a, _ := strangers(t)
	if _, err := s.Do(context.Background(), Ask{Do: Other, Song: "a"}); err != nil {
		t.Fatal(err)
	}
	s.Library = library.New([]library.File{{Path: "one", Title: "One (Live)", Artists: []string{"Band"}, Seconds: 200}})
	if s.look(a); a.State != Here || a.Path != "one" || a.Wrong != "" {
		t.Errorf("%q, %q, refused %q", a.State, a.Path, a.Wrong)
	}
}

// A fresh download is surer than a file in doubt, and a song somebody waits for
// was not removed.
func TestTheDownloadStaysBesideADoubt(t *testing.T) {
	for _, other := range []bool{false, true} {
		for _, asked := range []bool{false, true} {
			s, a, b := strangers(t)
			if other {
				s.State.Lists[1].Songs = nil // only a has the recording
				if _, err := s.Do(context.Background(), Ask{Do: Other, Song: "a"}); err != nil {
					t.Fatal(err)
				}
				a.State = NoMatch
			}
			x := *b
			x.ID, x.Link, x.State, x.Path, x.Strange = "x", "https://www.youtube.com/watch?v=x", Got, "live.opus", false
			if s.lookAgain(&x, asked); x.State != Got || x.Path != "live.opus" {
				t.Errorf("other %v, asked %v: %q, %q", other, asked, x.State, x.Path)
			}
		}
	}
}

// One answer settles a song under all its ids.
func TestOneAnswerForBothIDs(t *testing.T) {
	for _, started := range []bool{false, true} {
		s, a, b := strangers(t)
		if started {
			s.past = past{} // no run since the start
		}
		if _, err := s.Do(context.Background(), Ask{Do: Same, Song: "a"}); err != nil || a.Strange || b.Strange {
			t.Errorf("just started %v: %v, strange: %v %v", started, err, a.Strange, b.Strange)
		}
	}
}

// What MusicBrainz put together under two spellings still fits.
func TestTwoSpellingsOfOneRecording(t *testing.T) {
	s, a, b := strangers(t)
	a.Title, b.Title = "One", "Один"
	for _, x := range []*Song{a, b} {
		x.Known, x.Rules, x.Strange = &Known{Recording: brainz.Recording{ID: "r"}}, 0, false
	}
	s.recall()
	if s.look(b); b.Strange || b.Rules != match.Rules {
		t.Errorf("strange %v, rules %d", b.Strange, b.Rules)
	}
}

// A pair nobody could compare is no reason to give up a download.
func TestTheDownloadStaysWithoutAnAnswer(t *testing.T) {
	s, a, b := strangers(t)
	s.State.Lists[1].Songs = nil
	s.Library = library.New([]library.File{{Path: "one", Title: "Зимнее солнце (Live)", Artists: []string{"Band"}, Seconds: 200, ISRC: "DEAAA2400001"}})
	s.Recording = func(match.Song) (brainz.Recording, error) { return brainz.Recording{}, brainz.ErrAway }
	a.Rules, a.Strange = 0, false
	a.Known = &Known{Recording: brainz.Recording{ID: "r", Codes: []string{"DEAAA2400001"}}}
	x := *b
	x.ID, x.Link, x.State, x.Path, x.Strange = "x", "https://www.youtube.com/watch?v=x", Got, "live.opus", false
	if s.lookAgain(&x, false); x.State != Got || a.Rules == match.Rules {
		t.Errorf("%q, %q, rules %d", x.State, x.Path, a.Rules)
	}
}

// What proves the file for one id proves it for the other.
func TestTheProofOfAnotherID(t *testing.T) {
	s, a, b := strangers(t)
	s.Library = library.New([]library.File{{Path: "one", Title: "Зимнее солнце", Artists: []string{"Band"}, Seconds: 200, Spotify: "b"}})
	a.Rules, b.Rules = 0, 0
	s.look(a)
	s.look(b)
	if a.Strange || b.Strange {
		t.Errorf("strange: %v %v", a.Strange, b.Strange)
	}
}
