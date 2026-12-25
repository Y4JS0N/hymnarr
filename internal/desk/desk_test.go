package desk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/holyarrs-music-links/internal/playlist"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
)

func TestNotes(t *testing.T) {
	dir := t.TempDir()
	if err := Take(dir, nil); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"zzzzzzzz", "aaaaaaaa"} {
		if err := Leave(dir, id, playlist.Ask{Do: "add", Name: id}); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(int64(1000+i), 0)
		_ = os.Chtimes(filepath.Join(dir, notes, id+".json"), at, at)
	}
	for id, text := range map[string]string{"bbbbbbbb": "{", "cccccccc": `"` + strings.Repeat("x", noteMax) + `"`} {
		if err := os.WriteFile(filepath.Join(dir, notes, id+".json"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"", "../../etc", "short", "UPPERCASE"} {
		if Leave(dir, id, playlist.Ask{}) == nil {
			t.Errorf("the id %q was accepted", id)
		}
	}
	var good []string
	bad := 0
	if err := Take(dir, func(id string, a playlist.Ask, err error) {
		if err != nil {
			bad++
		} else {
			good = append(good, a.Name)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(good, " ") != "zzzzzzzz aaaaaaaa" || bad != 2 {
		t.Errorf("good %v, bad %d", good, bad)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, notes)); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
}

func TestDescribe(t *testing.T) {
	x := func(id, state string, filed int64) *playlist.Song {
		s := &playlist.Song{Track: upload.Track{Track: spotify.Track{ID: id}, Sure: id != "guess"}, State: state}
		if filed > 0 {
			s.Filed = time.Unix(filed, 0)
		}
		return s
	}
	st := &playlist.State{Lists: []*playlist.List{
		{Title: "One", Songs: []*playlist.Song{x("old", "here", 0), x("new", "here", 9), x("guess", "here", 5), x("gone", "gone", 0)}},
		{Title: "Two", Songs: []*playlist.Song{x("new", "here", 9), x("wait", "", 0)}},
		{Title: "Off", Off: true, Songs: []*playlist.Song{x("off", "", 0)}},
	}}
	var s Status
	s.Describe(st)
	if len(s.Lists) != 2 || s.Lists[0].Here != 3 || s.Lists[0].Gone != 1 {
		t.Errorf("lists %+v", s.Lists)
	}
	if len(s.Songs) != 2 || s.Songs[0].ID != "gone" || s.Songs[1].ID != "wait" {
		t.Errorf("songs %+v", s.Songs)
	}
	if len(s.Filed) != 2 || s.Filed[0].ID != "new" || s.Filed[1].Doubt == "" || s.Filed[0].Doubt != "" {
		t.Errorf("filed %+v", s.Filed)
	}
}
