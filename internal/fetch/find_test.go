package fetch

import (
	"context"
	"errors"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

type fake map[string][]ytmusic.Result

func (f fake) Search(_ context.Context, _, filter string) ([]ytmusic.Result, error) {
	return f[filter], nil
}

func (f fake) SearchAlbums(context.Context, string) ([]ytmusic.Result, error) {
	return f["albums"], nil
}

func (f fake) Release(_ context.Context, r ytmusic.Result) ([]ytmusic.Result, error) {
	return f[r.Release], nil
}

func TestFindOpensTheRelease(t *testing.T) {
	want := match.Song{Title: "Sonnentanz", Artists: []string{"Mariah Vale"}, Seconds: 109}
	fast := ytmusic.Result{ID: "fast", Title: "Sonnentanz (Sped Up)", Artists: want.Artists, Seconds: 95, Release: "single"}
	right := ytmusic.Result{ID: "right", Title: "Sonnentanz", Artists: want.Artists, Seconds: 110, Release: "single"}
	got, err := Find(context.Background(), fake{ytmusic.Songs: {fast}, "single": {right, fast}}, want, nil)
	if err != nil || got.ID != "right" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestFindOffersTheSongNotTheArtist(t *testing.T) {
	want := match.Song{Title: "Bald geschafft", Artists: []string{"bac"}, Seconds: 135}
	other := ytmusic.Result{ID: "other", Title: "Bis Dann", Artists: want.Artists, Seconds: 135}
	copied := ytmusic.Result{ID: "copied", Title: "Bald geschafft", Artists: []string{"Music Guy"}, Seconds: 135}
	got, err := Find(context.Background(), fake{ytmusic.Songs: {other}, ytmusic.Videos: {copied}}, want, nil)
	if !errors.Is(err, ErrNoMatch) || got.ID != "copied" {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = Find(context.Background(), fake{ytmusic.Songs: {other}}, want, nil)
	if !errors.Is(err, ErrNoMatch) || got.ID != "" {
		t.Fatalf("%+v %v", got, err)
	}
}

// Guests may be credited under another name. That may also be another recording,
// so a person is asked.
func TestFindAsksAboutOtherGuests(t *testing.T) {
	want := match.Song{Title: "Dreamin Of The Past (feat. Kanye West)", Artists: []string{"Pusha T"}, Seconds: 182}
	ye := ytmusic.Result{ID: "ye", Title: "Pusha T - Dreamin Of The Past ft. Ye (Lyric Video)", Artists: []string{"PUSHA T"}, Seconds: 183}
	got, err := Find(context.Background(), fake{ytmusic.Songs: {{ID: "other", Title: "Diet Coke", Artists: want.Artists, Seconds: 182}}, ytmusic.Videos: {ye}}, want, nil)
	if !errors.Is(err, ErrNoMatch) || got.ID != "ye" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestFind(t *testing.T) {
	want := match.Song{Title: "Stay", Artists: []string{"Rihanna"}, Seconds: 240}
	remix := ytmusic.Result{ID: "remix", Title: "Stay (Bootleg Remix)", Artists: []string{"Rihanna"}, Seconds: 240}
	right := ytmusic.Result{ID: "right", Title: "Rihanna - Stay (Official Video)", Artists: []string{"RihannaVEVO"}, Seconds: 243}
	got, err := Find(context.Background(), fake{ytmusic.Songs: {remix}, ytmusic.Videos: {right}}, want, nil)
	if err != nil || got.ID != "right" {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = Find(context.Background(), fake{ytmusic.Songs: {remix}}, want, nil)
	if !errors.Is(err, ErrNoMatch) || got.ID != "remix" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestFindTakesTheRightLength(t *testing.T) {
	want := match.Song{Title: "Sonnentanz", Artists: []string{"Mariah Vale"}, Seconds: 200}
	song := func(id string, sec float64) ytmusic.Result {
		return ytmusic.Result{ID: id, Title: want.Title, Artists: want.Artists, Seconds: sec}
	}
	for _, results := range [][]ytmusic.Result{
		{song("unknown", 0), song("long", 210), song("right", 201), song("short", 192)},
		{song("right", 201), song("long", 210), song("unknown", 0)},
		{song("right", 200), song("later", 200)},
	} {
		got, err := Find(context.Background(), fake{ytmusic.Songs: results}, want, nil)
		if err != nil || got.ID != "right" {
			t.Errorf("%+v %v", got, err)
		}
	}
}
