package spotify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const band = "https://open.spotify.com/artist/0123456789ab"

// shop is a Spotify with one artist: two albums and a single, newest first.
type shop struct {
	answer map[string]string // path and query to body, over the usual ones
	code   map[string]int
	quota  bool // every /tracks request is over it
	asked  []string
}

func (s *shop) client(t *testing.T) *Client {
	usual := map[string]string{
		"/token":                               `{"access_token":"t","expires_in":3600}`,
		"/artists/0123456789ab":                `{"name":"Band"}`,
		albumsAt + "0":                         `{"total":3,"items":[` + record("s", "single", "2024-05-01") + `,` + record("new", "album", "2024-06-01") + `]}`,
		albumsAt + "2":                         `{"total":3,"items":[` + record("old", "album", "2010") + `]}`,
		"/albums/s/tracks?limit=50&offset=0":   `{"total":3,"items":[` + plainSong("s1", "Hit (feat. Guest)", 200) + `,` + plainSong("s2", "Hit - Sped Up", 200) + `,` + plainSong("s3", "Other Name", 90) + `]}`,
		"/albums/new/tracks?limit=50&offset=0": `{"total":2,"items":[` + plainSong("n1", "Hit", 201) + `,` + plainSong("n2", "First", 100) + `]}`,
		"/albums/old/tracks?limit=50&offset=0": `{"total":1,"items":[` + plainSong("o1", "First", 100) + `]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := r.URL.RequestURI()
		s.asked = append(s.asked, at)
		if s.quota && r.URL.Path == "/tracks" {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"status":429,"reason":"QUOTA_EXCEEDED"}}`)
			return
		}
		if code := s.code[r.URL.Path]; code != 0 {
			w.WriteHeader(code)
			return
		}
		if body, ok := s.answer[at]; ok {
			fmt.Fprint(w, body)
		} else if body, ok := usual[at]; ok {
			fmt.Fprint(w, body)
		} else if r.URL.Path == "/tracks" {
			var all []string
			for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
				all = append(all, fullSong(id))
			}
			fmt.Fprint(w, `{"tracks":[`+strings.Join(all, ",")+`]}`)
		} else if id, ok := strings.CutPrefix(at, "/tracks/"); ok {
			fmt.Fprint(w, fullSong(id))
		} else {
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return &Client{ID: "a", Secret: "b", HTTP: srv.Client(), API: srv.URL, Auth: srv.URL + "/token"}
}

const albumsAt = "/artists/0123456789ab/albums?include_groups=album,single&limit=10&offset="

func record(id, kind, date string) string {
	return `{"id":"` + id + `","album_type":"` + kind + `","name":"Record ` + id + `","release_date":"` + date + `","artists":[{"name":"Band"}],"images":[{"url":"big","width":640}]}`
}

func plainSong(id, title string, seconds int) string {
	return fmt.Sprintf(`{"id":%q,"type":"track","name":%q,"duration_ms":%d,"track_number":4,"disc_number":2,"artists":[{"name":"Band"}]}`, id, title, seconds*1000)
}

// fullSong gives s3 the ISRC of n2; every other song has its own.
func fullSong(id string) string {
	isrc := id
	if id == "s3" {
		isrc = "N2"
	}
	return `{"id":"` + id + `","external_ids":{"isrc":"` + isrc + `"}}`
}

func ids(l List) string {
	var out []string
	for _, t := range l.Tracks {
		out = append(out, t.ID)
	}
	return strings.Join(out, " ")
}

func TestArtist(t *testing.T) {
	for _, c := range []struct {
		name string
		shop shop
		want string
	}{
		// s1 is n1 by name and n2 is o1. s3 has the ISRC of n2, so it is o1 too.
		{"every song once", shop{}, "o1 n1 s2"},
		{"albums in another order", shop{answer: map[string]string{
			albumsAt + "0": `{"total":3,"items":[` + record("old", "album", "2010") + `,` + record("new", "album", "2024-06-01") + `]}`,
			albumsAt + "2": `{"total":3,"items":[` + record("s", "single", "2024-05-01") + `]}`,
		}}, "o1 n1 s2"},
		{"no request for several songs", shop{code: map[string]int{"/tracks": 403}}, "o1 n1 s2"},
		{"a song not for sale stays", shop{answer: map[string]string{
			"/tracks?ids=o1,n1,n2,s1,s2,s3": `{"tracks":[null,null,null,null,null,null]}`,
		}}, "o1 n1 s2 s3"},
	} {
		l, err := c.shop.client(t).Read(context.Background(), band)
		if err != nil || l.Kind != "artist" || l.Name != "Band" || ids(l) != c.want {
			t.Errorf("%s: %q %s %q %v", c.name, ids(l), l.Kind, l.Name, err)
		}
	}
}

func TestArtistTracksAreComplete(t *testing.T) {
	l, err := new(shop).client(t).Read(context.Background(), band)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(l.Tracks[1])
	want, _ := json.Marshal(Track{ID: "n1", Title: "Hit", Artists: []string{"Band"}, Album: "Record new", AlbumID: "new", AlbumArtist: "Band",
		Date: "2024-06-01", Number: 4, Disc: 2, Seconds: 201, ISRC: "n1", Cover: "big"})
	if string(got) != string(want) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestPartOfAnArtistIsAnError(t *testing.T) {
	for _, c := range []struct {
		name string
		shop shop
	}{
		{"a page of albums is empty", shop{answer: map[string]string{albumsAt + "2": `{"total":3,"items":[]}`}}},
		{"the number of albums changes", shop{answer: map[string]string{albumsAt + "2": `{"total":2,"items":[]}`}}},
		{"an album comes twice", shop{answer: map[string]string{albumsAt + "2": `{"total":3,"items":[` + record("new", "album", "2024-06-01") + `]}`}}},
		{"an album cannot be read", shop{code: map[string]int{"/albums/s/tracks": 404}}},
		{"an album says nothing", shop{answer: map[string]string{"/albums/s/tracks?limit=50&offset=0": `{}`}}},
		{"songs are missing", shop{answer: map[string]string{"/tracks?ids=o1,n1,n2,s1,s2,s3": `{"tracks":[` + fullSong("o1") + `]}`}}},
		{"one song cannot be read", shop{code: map[string]int{"/tracks": 403, "/tracks/s2": 400}}},
	} {
		if l, err := c.shop.client(t).Read(context.Background(), band); err == nil || len(l.Tracks) != 0 {
			t.Errorf("%s: %q %v", c.name, ids(l), err)
		}
	}
}

func TestArtistAsksForManySongsAtOnce(t *testing.T) {
	var songs []string
	for i := range 50 {
		songs = append(songs, plainSong(fmt.Sprint("x", i), fmt.Sprint("Song ", i), 100))
	}
	s := shop{answer: map[string]string{"/albums/old/tracks?limit=50&offset=0": `{"total":50,"items":[` + strings.Join(songs, ",") + `]}`}}
	l, err := s.client(t).Read(context.Background(), band)
	if err != nil || len(l.Tracks) != 53 {
		t.Fatalf("%d songs, %v", len(l.Tracks), err)
	}
	s.asked = slices.DeleteFunc(s.asked, func(at string) bool { return !strings.HasPrefix(at, "/tracks") })
	if len(s.asked) != 2 {
		t.Errorf("asked %q", s.asked)
	}
}

func TestArtistReadAgainAsksOnlyForNews(t *testing.T) {
	s := shop{quota: true}
	c := s.client(t)
	count := func() (n int) {
		for _, at := range s.asked {
			if strings.HasPrefix(at, "/tracks") || strings.HasPrefix(at, "/albums/") {
				n++
			}
		}
		s.asked = nil
		return n
	}
	if _, err := c.Read(context.Background(), band); err == nil || count() != 4 {
		t.Fatalf("over the quota: %v", err)
	}
	s.quota = false
	for _, want := range []int{1, 0} { // the albums are known, then the ISRCs too
		l, err := c.Read(context.Background(), band)
		if n := count(); err != nil || ids(l) != "o1 n1 s2" || n != want {
			t.Errorf("%q, %v, %d requests, want %d", ids(l), err, n, want)
		}
	}
	s.answer = map[string]string{
		albumsAt + "0":                       `{"total":1,"items":[` + record("x", "single", "2026-01-01") + `]}`,
		"/albums/x/tracks?limit=50&offset=0": `{"total":1,"items":[` + plainSong("x1", "News", 100) + `]}`,
	}
	if l, err := c.Read(context.Background(), band); err != nil || ids(l) != "x1" || count() != 2 {
		t.Errorf("a new single: %q %v", ids(l), err)
	}
}

func TestOnce(t *testing.T) {
	song := func(title, isrc string, seconds float64, artists ...string) Track {
		return Track{Title: title, ISRC: isrc, Seconds: seconds, Artists: artists}
	}
	hit := song("Hit", "A", 200, "Band")
	for _, c := range []struct {
		name string
		a, b Track
		same bool
	}{
		{"same ISRC", hit, song("Hit 2024", "a", 260, "Band"), true},
		{"same name", hit, song("HIT!", "B", 202, "Band"), true},
		{"a guest in the title", hit, song("Hit (feat. Guest)", "", 200, "Band", "Guest"), true},
		{"other length", hit, song("Hit", "B", 210, "Band"), false},
		{"live", hit, song("Hit - Live at Home", "B", 200, "Band"), false},
		{"other artist", hit, song("Hit", "B", 200, "Someone"), false},
		{"nearly the same name", song("Sommer", "A", 200, "Band"), song("Sommers", "B", 200, "Band"), false},
		{"same remix", song("Hit - Tom Remix", "A", 200, "Band"), song("Hit (Tom Remix)", "B", 200, "Band"), true},
		{"two remixes", song("Hit (Tom Remix)", "A", 200, "Band"), song("Hit (Tim Remix)", "B", 200, "Band"), false},
	} {
		if got := len(once([]Track{c.a, c.b})) == 1; got != c.same {
			t.Errorf("%s: same is %v", c.name, got)
		}
	}
}

// An album can hold a song that is not for sale and has no page of its own.
func TestArtistWithASongNobodyKnows(t *testing.T) {
	s := shop{code: map[string]int{"/tracks": 403, "/tracks/s2": 404}}
	if l, err := s.client(t).Read(context.Background(), band); err != nil || ids(l) != "o1 n1 s2" {
		t.Errorf("%q %v", ids(l), err)
	}
}

func TestATokenThatEndsEarly(t *testing.T) {
	given := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			given++
			fmt.Fprintf(w, `{"access_token":"t%d","expires_in":3600}`, given)
		case r.Header.Get("Authorization") != "Bearer t2":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			fmt.Fprint(w, `{"id":"0123456789ab","name":"One"}`)
		}
	}))
	defer srv.Close()
	c := &Client{ID: "a", Secret: "b", HTTP: srv.Client(), API: srv.URL, Auth: srv.URL + "/token"}
	if l, err := c.Read(context.Background(), "https://open.spotify.com/track/0123456789ab"); err != nil || l.Name != "One" || given != 2 {
		t.Errorf("%+v %v after %d tokens", l, err, given)
	}
}

func TestATokenThatEndsBetweenTwoTries(t *testing.T) {
	given, asked := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			given++
			fmt.Fprintf(w, `{"access_token":"t%d","expires_in":3600}`, given)
			return
		}
		switch asked++; {
		case asked == 1:
			w.WriteHeader(http.StatusBadGateway)
		case r.Header.Get("Authorization") == "Bearer t1":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			fmt.Fprint(w, `{"id":"0123456789ab","name":"One"}`)
		}
	}))
	defer srv.Close()
	c := &Client{ID: "a", Secret: "b", HTTP: srv.Client(), API: srv.URL, Auth: srv.URL + "/token"}
	if l, err := c.Read(context.Background(), "https://open.spotify.com/track/0123456789ab"); err != nil || l.Name != "One" || given != 2 {
		t.Errorf("%+v %v after %d tokens", l, err, given)
	}
}

func TestAlbum(t *testing.T) {
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			fmt.Fprint(w, `{"access_token":"t","expires_in":3600}`)
			return
		}
		asked++
		fmt.Fprint(w, `{"total":2,"items":[{"id":"a","name":"One","track_number":1,"disc_number":1,"duration_ms":1000,"artists":[{"name":"Band"}]},{"id":"b","name":"Two","track_number":2,"disc_number":1,"duration_ms":2000,"artists":[{"name":"Band"}]}]}`)
	}))
	defer s.Close()
	c := &Client{ID: "x", Secret: "y", HTTP: s.Client(), API: s.URL, Auth: s.URL + "/token"}
	song := Track{ID: "a", Album: "Rivers", AlbumID: "id", AlbumArtist: "The Band", Date: "2001"}
	for range 2 {
		got, err := c.Album(context.Background(), song)
		if err != nil || len(got) != 2 || got[1].Number != 2 || got[1].Album != "Rivers" || got[1].AlbumArtist != "The Band" || got[1].Date != "2001" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	song.AlbumID = ""
	if got, err := c.Album(context.Background(), song); err != nil || len(got) != 0 || asked != 1 {
		t.Errorf("without an id: %v %v", got, err)
	}
}

func TestAlbumLinksHaveCodes(t *testing.T) {
	const link = "https://open.spotify.com/album/0123456789ab"
	s := &shop{answer: map[string]string{
		"/albums/0123456789ab":                          `{"id":"0123456789ab","name":"Rivers"}`,
		"/albums/0123456789ab/tracks?limit=50&offset=0": `{"total":2,"items":[` + plainSong("a", "One", 200) + `,` + plainSong("b", "Two", 200) + `]}`,
	}}
	l, err := s.client(t).Read(context.Background(), link)
	if err != nil || len(l.Tracks) != 2 || l.Tracks[0].ISRC != "a" || l.Tracks[1].ISRC != "b" {
		t.Errorf("%+v %v", l, err)
	}
	s.code = map[string]int{"/tracks": http.StatusForbidden, "/tracks/a": http.StatusForbidden, "/tracks/b": http.StatusForbidden}
	if l, err := s.client(t).Read(context.Background(), link); err != nil || ids(l) != "a b" {
		t.Errorf("without the codes: %+v %v", l, err)
	}
}

func TestOnlyARefusalBlamesTheKey(t *testing.T) {
	for code, blamed := range map[int]bool{400: true, 401: true, 403: true, 500: false, 503: false} {
		s := &shop{code: map[string]int{"/token": code}}
		_, err := s.client(t).Read(context.Background(), band)
		if err == nil || strings.Contains(err.Error(), "client ID") != blamed {
			t.Errorf("%d: %v", code, err)
		}
	}
}
