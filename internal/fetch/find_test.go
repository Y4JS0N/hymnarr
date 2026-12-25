package fetch

import (
	"context"
	"errors"
	"testing"

	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
	"github.com/Y4JS0N/holyarrs-music-links/internal/ytmusic"
)

type fake map[string][]ytmusic.Result

func (f fake) Search(_ context.Context, _, filter string) ([]ytmusic.Result, error) {
	return f[filter], nil
}

func (f fake) Release(_ context.Context, r ytmusic.Result) ([]ytmusic.Result, error) {
	return f[r.Release], nil
}

func TestFindOpensTheRelease(t *testing.T) {
	want := match.Song{Title: "Sonnentanz", Artists: []string{"Mariah Vale"}, Seconds: 109}
	fast := ytmusic.Result{ID: "fast", Title: "Sonnentanz (Sped Up)", Artists: want.Artists, Seconds: 95, Release: "single"}
	right := ytmusic.Result{ID: "right", Title: "Sonnentanz", Artists: want.Artists, Seconds: 110, Release: "single"}
	got, err := Find(context.Background(), fake{ytmusic.Songs: {fast}, "single": {right, fast}}, want)
	if err != nil || got.ID != "right" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestFindOffersTheSongNotTheArtist(t *testing.T) {
	want := match.Song{Title: "Bald geschafft", Artists: []string{"bac"}, Seconds: 135}
	other := ytmusic.Result{ID: "other", Title: "Bis Dann", Artists: want.Artists, Seconds: 135}
	copied := ytmusic.Result{ID: "copied", Title: "Bald geschafft", Artists: []string{"Music Guy"}, Seconds: 135}
	got, err := Find(context.Background(), fake{ytmusic.Songs: {other}, ytmusic.Videos: {copied}}, want)
	if !errors.Is(err, ErrNoMatch) || got.ID != "copied" {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = Find(context.Background(), fake{ytmusic.Songs: {other}}, want)
	if !errors.Is(err, ErrNoMatch) || got.ID != "" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestFind(t *testing.T) {
	want := match.Song{Title: "Stay", Artists: []string{"Rihanna"}, Seconds: 240}
	remix := ytmusic.Result{ID: "remix", Title: "Stay (Bootleg Remix)", Artists: []string{"Rihanna"}, Seconds: 240}
	right := ytmusic.Result{ID: "right", Title: "Rihanna - Stay (Official Video)", Artists: []string{"RihannaVEVO"}, Seconds: 243}
	got, err := Find(context.Background(), fake{ytmusic.Songs: {remix}, ytmusic.Videos: {right}}, want)
	if err != nil || got.ID != "right" {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = Find(context.Background(), fake{ytmusic.Songs: {remix}}, want)
	if !errors.Is(err, ErrNoMatch) || got.ID != "remix" {
		t.Fatalf("%+v %v", got, err)
	}
}
