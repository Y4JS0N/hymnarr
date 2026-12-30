package desk

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/twins"
	"github.com/Y4JS0N/hymnarr/internal/upload"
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
		{Title: "Off", Off: true, Songs: []*playlist.Song{x("off", "", 0), x("had", "here", 9), x("old", "gone", 0), x("back", "gone", 0)}},
	}}
	left := x("left", "failed", 0)
	left.Left = true
	st.Lists[0].Songs = append(st.Lists[0].Songs, left)
	var s Status
	s.Describe(st)
	if len(s.Lists) != 2 || s.Lists[0].Here != 3 || s.Lists[0].Gone != 1 {
		t.Errorf("lists %+v", s.Lists)
	}
	if len(s.Songs) != 3 || s.Songs[0].ID != "gone" || s.Songs[1].ID != "wait" || s.Songs[2].ID != "back" {
		t.Errorf("songs %+v", s.Songs)
	}
	if len(s.Filed) != 2 || s.Filed[0].ID != "new" || s.Filed[1].Doubt == "" || s.Filed[0].Doubt != "" {
		t.Errorf("filed %+v", s.Filed)
	}
	// It is shown again as soon as another list or a person wants it.
	left.Soon = true
	if s = (Status{}); true {
		s.Describe(st)
	}
	if !slices.ContainsFunc(s.Songs, func(v Song) bool { return v.ID == "left" }) {
		t.Errorf("nobody sees the song they asked for: %+v", s.Songs)
	}
}

func TestSettings(t *testing.T) {
	dir := t.TempDir()
	if _, found, err := ReadSettings(dir); found || err != nil {
		t.Fatal(found, err)
	}
	if err := SaveSettings(dir, Settings{Proxy: "http://p:1", Limit: -1, Pause: 99999}); err != nil {
		t.Fatal(err)
	}
	s, found, err := ReadSettings(dir)
	if !found || err != nil || s != (Settings{Proxy: "http://p:1", Pause: 3600, Hours: 1}) {
		t.Errorf("%+v %v %v", s, found, err)
	}
	_ = SaveSettings(dir, Settings{Limit: 1 << 60, Hours: 9999999})
	if s, _, err := ReadSettings(dir); err != nil || s != (Settings{Limit: 1_000_000, Hours: 8760}) {
		t.Errorf("far too much: %+v %v", s, err)
	}
	path := filepath.Join(dir, settingsFile)
	if i, err := os.Stat(path); err != nil || i.Mode().Perm() != 0o600 {
		t.Error("others can read the password")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadSettings(dir); err == nil {
		t.Error("damaged settings were taken")
	}
}

func TestRepeat(t *testing.T) {
	var s Status
	if s.Repeat(nil); s.Twins == nil || s.Double != 0 {
		t.Error("none found must not look like not searched yet")
	}
	if s.Repeat(make([]twins.Group, mostTwins+7)); len(s.Twins) != mostTwins || s.Double != mostTwins+7 {
		t.Errorf("%d of %d", len(s.Twins), s.Double)
	}
}

func TestANoteThatStays(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"aaaaaaaa", "bbbbbbbb"} {
		if err := Leave(dir, id, playlist.Ask{Do: "sync"}); err != nil {
			t.Fatal(err)
		}
	}
	at := filepath.Join(dir, notes)
	if err := os.Chmod(at, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(at, 0o755)
	if os.Getuid() == 0 {
		t.Skip("root may remove everything")
	}
	stuck := 0
	if err := Take(dir, func(_ string, _ playlist.Ask, err error) {
		if errors.Is(err, ErrStuck) {
			stuck++
		}
	}); err != nil || stuck != 2 {
		t.Errorf("%d stuck, %v", stuck, err)
	}
}
