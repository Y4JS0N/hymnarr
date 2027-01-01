package playlist

import (
	"context"
	"testing"
	"time"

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
