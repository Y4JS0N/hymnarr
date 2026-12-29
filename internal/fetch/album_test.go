package fetch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

// The third song of an album, under other names and in other places.
func TestFindOnTheAlbum(t *testing.T) {
	band := []string{"Band"}
	names := []string{"Morning", "Candle", "Schwanensee", "Thunder", "Velvet", "Compass"}
	const plain, other = "Swan Lake", "Schwanensee"
	for _, c := range []struct {
		what, title string
		seconds     float64 // of the upload; the song has 203
		beside      int
		change      func([]ytmusic.Result) []ytmusic.Result
		found       bool
	}{
		{"another language", plain, 203, 5, nil, true},
		{"a second off, but the others are not", plain, 204, 5, nil, false},
		{"a second off, as others are", plain, 204, 5, func(r []ytmusic.Result) []ytmusic.Result { r[0].Seconds--; return r }, true},
		{"nearly the name", "Schwanen See Suite", 203, 3, nil, true},
		{"too few songs known", other + " x", 203, 2, nil, false},
		{"another length", plain, 210, 5, nil, false},
		{"a live version", other + " (Live)", 203, 5, nil, false},
		{"another part", other + " 2", 203, 5, nil, false},
		{"three songs do not vouch for any name", plain, 203, 3, func(r []ytmusic.Result) []ytmusic.Result {
			for i := range 6 {
				r = append(r, ytmusic.Result{ID: "more", Title: fmt.Sprint("More ", i), Artists: band, Seconds: 90, Place: 7 + i})
			}
			return r
		}, false},
		{"a bonus song in front", plain, 203, 5, func(r []ytmusic.Result) []ytmusic.Result {
			for i := range r {
				r[i].Place++
			}
			return append([]ytmusic.Result{{ID: "bonus", Title: "Bonus", Artists: band, Seconds: 203, Place: 1}}, r...)
		}, true},
		{"another order", plain, 203, 5, func(r []ytmusic.Result) []ytmusic.Result {
			for i := range r {
				r[i].Place = len(r) - i
			}
			return r
		}, false},
		{"the title is in another place", "Compass Two", 203, 5, func(r []ytmusic.Result) []ytmusic.Result {
			r[2].ID = "neighbour"
			return append(r, ytmusic.Result{ID: "right", Title: other, Artists: band, Seconds: 204, Place: 7})
		}, true},
		{"the title is there with another length", "Compass Two", 203, 5, func(r []ytmusic.Result) []ytmusic.Result {
			return append(r, ytmusic.Result{ID: "long", Title: other, Artists: band, Seconds: 300, Place: 7})
		}, false},
		{"it is not there", plain, 203, 5, func(r []ytmusic.Result) []ytmusic.Result { return append(r[:2:2], r[3:]...) }, false},
	} {
		var beside []spotify.Track
		var tracks []ytmusic.Result
		var want spotify.Track
		for i, n := range names {
			s := spotify.Track{ID: n, Title: n, Artists: band, Album: "Rivers", AlbumArtist: "Band", Number: i + 1, Disc: 1, Seconds: 201 + float64(i)}
			r := ytmusic.Result{ID: n, Title: n, Artists: band, Seconds: s.Seconds, Place: i + 1}
			if i == 2 {
				want, r.ID, r.Title, r.Seconds = s, "right", c.title, c.seconds
			} else if len(beside) < c.beside {
				beside = append(beside, s)
			}
			tracks = append(tracks, r)
		}
		for i := range 4 { // a playlist holds other albums too
			beside = append(beside, spotify.Track{Title: fmt.Sprint("Other ", i), Artists: band, Album: "Other", AlbumArtist: "Band", Number: 4 + i, Seconds: 150})
		}
		// The site sends the whole album.
		full := append(slices.Clone(beside), want)
		ask := func(context.Context, spotify.Track) ([]spotify.Track, error) { return full, nil }
		if c.beside < 3 {
			ask = nil
		}
		if c.change != nil {
			tracks = c.change(tracks)
		}
		f := fake{"albums": {{Title: "Rivers (Karaoke Version)", Artists: band, Release: "sung"}, {Title: "Rivers (Deluxe Edition)", Artists: band, Release: "album"}}, "album": tracks}
		got, err := Find(context.Background(), f, match.Song{Title: want.Title, Artists: want.Artists, Seconds: want.Seconds}, &Place{want, beside, ask})
		if (err == nil && got.ID == "right") != c.found || err == nil && !c.found {
			t.Errorf("%s: %+v %v", c.what, got, err)
		}
		if _, err := Find(context.Background(), f, match.Song{Title: want.Title, Artists: want.Artists, Seconds: want.Seconds}, &Place{want, beside, ask}, "right"); err == nil {
			t.Errorf("%s: a person had turned it down", c.what)
		}
	}
}

// With too few songs of the album on the lists, the whole album is asked for.
func TestFindAsksForTheAlbum(t *testing.T) {
	band := []string{"Band"}
	var all []spotify.Track
	var tracks []ytmusic.Result
	for i, n := range []string{"Morning", "Candle", "Swan Lake", "Thunder", "Velvet"} {
		s := spotify.Track{ID: n, Title: n, Artists: band, Album: "Rivers", AlbumArtist: "Band", Number: i + 1, Disc: 1, Seconds: 201 + float64(i)}
		all = append(all, s)
		tracks = append(tracks, ytmusic.Result{ID: n, Title: n, Artists: band, Seconds: s.Seconds, Place: i + 1})
	}
	tracks[2].Title = "Schwanensee"
	f := fake{"albums": {{Title: "Rivers", Artists: band, Release: "album"}}, "album": tracks}
	want := match.Song{Title: "Swan Lake", Artists: band, Seconds: 203}
	asked := 0
	ask := func(context.Context, spotify.Track) ([]spotify.Track, error) { asked++; return all, nil }
	if got, err := Find(context.Background(), f, want, &Place{all[2], all[:1], ask}); err != nil || got.ID != "Swan Lake" || asked != 2 {
		t.Errorf("%+v %v, asked %d times", got, err, asked)
	}
	if got, err := Find(context.Background(), f, want, &Place{all[2], all, ask}); err != nil || got.ID != "Swan Lake" || asked != 3 {
		t.Errorf("with enough known: %+v %v, asked %d times", got, err, asked)
	}
	// A song the lists do not hold stands in this one's place on another edition.
	tracks[2].Title, tracks[3].Title = "Thunder", "Compass"
	if got, err := Find(context.Background(), f, want, &Place{all[2], append(all[:2:2], all[4]), ask}); err == nil {
		t.Errorf("another song of the album: %+v", got)
	}
	tracks[2].Title, tracks[3].Title = "Schwanensee", "Thunder"
	if got, err := Find(context.Background(), f, want, &Place{all[2], all, nil}); err == nil {
		t.Errorf("nobody vouches for the name: %+v", got)
	}
	fails := func(context.Context, spotify.Track) ([]spotify.Track, error) { return nil, errors.New("offline") }
	if _, err := Find(context.Background(), f, want, &Place{all[2], nil, fails}); !errors.Is(err, ErrNoMatch) {
		t.Errorf("without an answer: %v", err)
	}
}
