package ytmusic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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

func TestVersion(t *testing.T) {
	if v := version(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)); v != "1.20261224.01.00" {
		t.Error(v)
	}
}
