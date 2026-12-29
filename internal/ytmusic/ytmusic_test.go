package ytmusic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/upload"
)

func TestSearchReadsRows(t *testing.T) {
	run := func(text, page string) string {
		return fmt.Sprintf(`{"text":%q,"navigationEndpoint":{"browseEndpoint":{"browseEndpointContextSupportedConfigs":{"browseEndpointContextMusicConfig":{"pageType":%q}}}}}`, text, page)
	}
	col := func(runs string) string {
		return `{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[` + runs + `]}}}`
	}
	row := func(id, second string) string {
		return `{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"` + id + `"},"flexColumns":[` + col(`{"text":"Hello"}`) + `,` + col(second) + `]}}`
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"contents":[{"any":[`+
			row("one", run("Adele", "MUSIC_PAGE_TYPE_ARTIST")+`,{"text":" • "},`+run("25", "MUSIC_PAGE_TYPE_ALBUM")+`,{"text":" • "},{"text":"4:56"}`)+`,`+
			row("two", `{"text":"Small Band"},{"text":" • "},{"text":"1:00:05"}`)+`,`+
			row("none", `{"text":"No length"}`)+`]}]}`)
	}))
	defer s.Close()
	got, err := (&Client{HTTP: s.Client(), Base: s.URL}).Search(context.Background(), "hello", Songs)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if g := got[0]; g.Artists[0] != "Adele" || g.Album != "25" || g.Seconds != 296 {
		t.Errorf("%+v", g)
	}
	if g := got[1]; g.Artists[0] != "Small Band" || g.Seconds != 3605 {
		t.Errorf("%+v", g)
	}
}

func TestReleaseReadsLengths(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/browse" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"rows":[{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"one"},
			"flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Sonnentanz"}]}}},
				{"musicResponsiveListItemFlexColumnRenderer":{"text":{}}},
				{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"4.8K plays"}]}}}],
			"fixedColumns":[{"musicResponsiveListItemFixedColumnRenderer":{"text":{"runs":[{"text":"1:50"}]}}}]}}]}`)
	}))
	defer s.Close()
	got, err := (&Client{HTTP: s.Client(), Base: s.URL}).Release(context.Background(), Result{Release: "x", Album: "Single", Artists: []string{"Mariah Vale"}})
	if err != nil || len(got) != 1 || got[0].Seconds != 110 || got[0].Artists[0] != "Mariah Vale" || got[0].Album != "Single" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAlbums(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "search") {
			fmt.Fprint(w, `{"x":[{"musicResponsiveListItemRenderer":{"navigationEndpoint":{"browseEndpoint":{"browseId":"MPREb_1"}},"flexColumns":[
				{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Rivers"}]}}},
				{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Album"},{"text":" • "},{"text":"Band"},{"text":" • "},{"text":"1967"}]}}}]}}]}`)
			return
		}
		row := func(id, title string) string {
			return `{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"` + id + `"},"flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"` + title + `"}]}}}],
				"fixedColumns":[{"musicResponsiveListItemFixedColumnRenderer":{"text":{"runs":[{"text":"2:51"}]}}}]}}`
		}
		fmt.Fprint(w, `{"x":[`+row("a", "One")+`,`+row("", "Not for sale")+`,`+row("c", "Three")+`]}`)
	}))
	defer s.Close()
	c := &Client{HTTP: s.Client(), Base: s.URL}
	albums, err := c.SearchAlbums(context.Background(), "x")
	if err != nil || len(albums) != 1 || albums[0].Release != "MPREb_1" || albums[0].Title != "Rivers" || len(albums[0].Artists) != 1 || albums[0].Artists[0] != "Band" {
		t.Fatalf("%+v %v", albums, err)
	}
	songs, err := c.Release(context.Background(), albums[0])
	if err != nil || len(songs) != 2 || songs[1].Place != 3 || songs[1].Artists[0] != "Band" {
		t.Errorf("%+v %v", songs, err)
	}
}

func TestRefused(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer s.Close()
	if _, err := (&Client{HTTP: s.Client(), Base: s.URL}).Search(context.Background(), "x", Songs); !errors.Is(err, upload.ErrRefused) {
		t.Error(err)
	}
}

func TestVersion(t *testing.T) {
	if v := version(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)); v != "1.20261224.01.00" {
		t.Error(v)
	}
}

func TestChangedAnswers(t *testing.T) {
	answer := `{"contents":[{"messageRenderer":{"text":"No results"}}]}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, answer) }))
	defer s.Close()
	c := &Client{HTTP: s.Client(), Base: s.URL}
	if got, err := c.Search(context.Background(), "x", Songs); err != nil || len(got) != 0 {
		t.Errorf("nothing found: %v %v", got, err)
	}
	answer = `{"contents":[{"musicResponsiveListItemRenderer":{"newColumns":[]}}]}`
	if _, err := c.Search(context.Background(), "x", Songs); err == nil {
		t.Error("rows without songs passed for no match")
	}
}

// Rows that cannot be played are an honest answer, and the search goes on.
func TestRowsWithoutASong(t *testing.T) {
	col := `"flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Hello"}]}}}]`
	song := `{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"one"},` + col + `}}`
	for name, c := range map[string]struct {
		rows    string
		changed bool
	}{
		"not for sale":   {`{"musicResponsiveListItemRenderer":{` + col + `}}`, false},
		"no length":      {song, false},
		"never a length": {song + `,` + song + `,` + song, true},
		"no names":       {`{"musicResponsiveListItemRenderer":{"newColumns":[]}}`, true},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"contents":[`+c.rows+`]}`) }))
		if _, err := (&Client{HTTP: s.Client(), Base: s.URL}).Search(context.Background(), "x", Songs); (err != nil) != c.changed {
			t.Errorf("%s: %v", name, err)
		}
		s.Close()
	}
}
