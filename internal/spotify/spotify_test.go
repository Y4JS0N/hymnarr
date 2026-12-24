package spotify

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fake(t *testing.T, items func(offset string) string) *Client {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"access_token":"t","expires_in":3600}`)
	})
	mux.HandleFunc("/playlists/0123456789ab", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"name":"Mix"}`) })
	mux.HandleFunc("/playlists/0123456789ab/items", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, items(r.URL.Query().Get("offset")))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return &Client{ID: "a", Secret: "b", HTTP: s.Client(), API: s.URL, Auth: s.URL + "/token"}
}

const mix = "https://open.spotify.com/playlist/0123456789ab?si=x"

func song(n string) string {
	return `{"item":{"id":"` + n + `","type":"track","name":"` + n + `","duration_ms":61000,"external_ids":{"isrc":"X"},"artists":[{"name":"A"}],"album":{"name":"L","images":[{"url":"small","width":64},{"url":"big","width":640}]}}}`
}

func TestPlaylistReadsEveryPage(t *testing.T) {
	c := fake(t, func(o string) string {
		if o == "0" {
			return `{"total":4,"items":[` + song("one") + `,{"item":null}]}`
		}
		return `{"total":4,"items":[` + song("two") + `,{"item":{"id":"e","type":"episode","name":"Podcast"}}]}`
	})
	l, err := c.Read(context.Background(), mix)
	if err != nil || l.Name != "Mix" || len(l.Tracks) != 2 || l.Skipped != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	if x := l.Tracks[1]; x.Title != "two" || x.Seconds != 61 || x.Cover != "big" || x.ISRC != "X" {
		t.Fatalf("%+v", x)
	}
}

func TestShortPlaylistIsAnError(t *testing.T) {
	c := fake(t, func(o string) string {
		if o == "0" {
			return `{"total":9,"items":[` + song("one") + `]}`
		}
		return `{"total":9,"items":[]}`
	})
	if _, err := c.Read(context.Background(), mix); err == nil || !strings.Contains(err.Error(), "1 of 9") {
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	if k, id, ok := Parse("https://open.spotify.com/intl-de/track/0123456789ab?si=1"); !ok || k != "track" || id != "0123456789ab" {
		t.Fatal(k, id, ok)
	}
	if _, _, ok := Parse("https://open.spotify.com.evil.test/track/0123456789ab"); ok {
		t.Fatal("took another host")
	}
}
