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
