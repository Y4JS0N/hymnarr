package upload

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestName(t *testing.T) {
	known := NewArtists([]string{"Charli xcx", "Tate McRae", "Alizée", "Simon & Garfunkel"})
	for _, c := range []struct {
		title, uploader, artists, want string
		sure                           bool
	}{
		{"Charli XCX - break the rules (Gravagerz remix)", "Gravagerz", "Charli xcx", "break the rules (Gravagerz remix)", true},
		{"Of Monsters and Men - Little Talks (Carter Walsh Remix)", "NALYRO", "Of Monsters and Men", "Little Talks (Carter Walsh Remix)", true},
		// The song first: the uploader or the library gives it away.
		{"The Emptiness Machine (Official Music Video) - Linkin Park", "Linkin Park", "Linkin Park", "The Emptiness Machine", true},
		{"vintage vuitton - earfzilla", "earfzilla", "earfzilla", "vintage vuitton", true},
		{"One Track Mind - Tate Mcrae (UNRELEASED)", "N4T Mcrae", "Tate McRae", "One Track Mind (UNRELEASED)", true},
		// What kind of version it is must survive, whatever is around it.
		{"Amy Macdonald - Slow It Down | Tekknotherapie HardTekk Bootleg", "tekknotherapie", "Amy Macdonald", "Slow It Down (Tekknotherapie HardTekk Bootleg)", true},
		{"Alizée - Gourmandises [Slowed & Reverb]", "Ripins Shepard", "Alizée", "Gourmandises (Slowed & Reverb)", true},
		{"Tate McRae - greedy (cassö remix Audio)", "Tate McRae", "Tate McRae", "greedy (cassö remix)", true},
		{"Santigold - Disparate Youth (Sam SIlver Remix) [House]", "SAMOGON RECORDS", "Santigold", "Disparate Youth (Sam SIlver Remix)", true},
		{"Jule X, Astro Burger & ANRU - Wieso kompliziert? (prod. Mondetto)", "Vokuhila Mafia", "Jule X; Astro Burger; ANRU", "Wieso kompliziert?", false},
		{"Simon & Garfunkel - Mrs. Robinson (Someone Remix)", "x", "Simon & Garfunkel", "Mrs. Robinson (Someone Remix)", true},
		// No artist in the title: never sure.
		{"Black Beatles (Leo Walt Remix) | TikTok Viral Remix 2025", "NALYRO", "Leo Walt", "Black Beatles (Leo Walt Remix)", false},
		{"Just Dance (Club Remix) @neverbadagain", "neverbadagain", "neverbadagain", "Just Dance (Club Remix)", false},
		{"dj hardwick - they call me sonic", "nicole", "dj hardwick", "they call me sonic", false},
		{"(Official Video)", "Someone - Topic", "Someone", "(Official Video)", false},
	} {
		g := Name(c.title, c.uploader, known)
		if got := strings.Join(g.Artists, "; "); got != c.artists || g.Title != c.want || g.Sure != c.sure || g.Sure != (g.Why == "") {
			t.Errorf("%s: got %q %q sure %v (%s)", c.title, got, g.Title, g.Sure, g.Why)
		}
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"https://youtu.be/abcdefghijk?si=abc":                                    "https://www.youtube.com/watch?v=abcdefghijk",
		"https://www.youtube.com/watch?v=abcdefghijk&list=RDabcdefghijk&index=3": "https://www.youtube.com/watch?v=abcdefghijk",
		"https://music.youtube.com/watch?v=abcdefghijk":                          "https://www.youtube.com/watch?v=abcdefghijk",
		"https://youtube.com/shorts/abcdefghijk":                                 "https://www.youtube.com/watch?v=abcdefghijk",
		"https://youtube.com/playlist?list=PL0123456789abcdefABCDEF&si=x":        "https://www.youtube.com/playlist?list=PL0123456789abcdefABCDEF",
		"https://www.youtube.com/@some.one":                                      "https://www.youtube.com/@some.one/videos",
		"https://soundcloud.com/some-one/a-song?utm_source=x":                    "https://soundcloud.com/some-one/a-song",
		"https://someone.bandcamp.com/track/a-song":                              "https://someone.bandcamp.com/track/a-song",
		"http://youtu.be/abcdefghijk":                                            "",
		"https://youtu.be.evil.example/abcdefghijk":                              "",
		"https://evilbandcamp.com/track/x":                                       "",
		"https://user@youtu.be/abcdefghijk":                                      "",
		"https://youtu.be:8080/abcdefghijk":                                      "",
		"--exec=id":                                                              "",
		"file:///etc/passwd":                                                     "",
	} {
		if got, ok := Parse(in); got != want || ok != (want != "") {
			t.Errorf("%s: got %q %v", in, got, ok)
		}
	}
}

func TestRead(t *testing.T) {
	list, err := parseInfo([]byte(`{"_type":"playlist","id":"OLAK5uy_x","title":"Album - Fore!","entries":[
		{"id":"atiJkXBEJks","title":"Jacob's Ladder","uploader":"hueylewisofficial","duration":214,"url":"https://www.youtube.com/watch?v=atiJkXBEJks"},
		{"id":"aaaaaaaaaaa","title":"[Private video]","duration":null,"url":"https://www.youtube.com/watch?v=aaaaaaaaaaa"},null]}`), nil)
	if err != nil || list.Kind != "album" || list.Name != "Fore!" || len(list.Tracks) != 1 || list.Skipped != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if a := list.Tracks[0]; a.Album != "Fore!" || a.Number != 1 || a.Link != "https://www.youtube.com/watch?v=atiJkXBEJks" {
		t.Fatalf("%+v", a)
	}
	list, err = parseInfo([]byte(`{"id":"lmnopqrstuv","title":"BULLESOHN","track":"BULLESOHN","artists":["slaymobil","bassluder"],"album":"BULLESOHN",
		"uploader":"slaymobil - Topic","duration":148,"release_date":"20261217","upload_date":"20261216","webpage_url":"https://www.youtube.com/watch?v=lmnopqrstuv"}`), nil)
	if err != nil || len(list.Tracks) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if a := list.Tracks[0]; !a.Sure || a.Date != "2026-12-17" || len(a.Artists) != 2 || a.AlbumArtist != "slaymobil" {
		t.Fatalf("%+v", a)
	}
	if _, err := parseInfo([]byte(`{"id":"x","title":"radio","live_status":"is_live","webpage_url":"https://www.youtube.com/watch?v=abcdefghijk"}`), nil); err == nil {
		t.Fatal("a live stream was taken")
	}
}

type answers map[string]string // address, and where it sends its visitors

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	to, ok := a[r.URL.String()]
	if !ok {
		return nil, errors.New("asked for " + r.URL.String())
	}
	w := httptest.NewRecorder()
	if to != "" {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
	}
	return w.Result(), nil
}

func TestStays(t *testing.T) {
	c := &http.Client{Transport: answers{
		"https://good.bandcamp.com/track/x": "", "https://old.bandcamp.com/track/x": "https://Good.Bandcamp.com/track/x", "https://Good.Bandcamp.com/track/x": "",
		"https://bad.bandcamp.com/track/x": "https://192.168.1.1/", "https://plain.bandcamp.com/track/x": "http://good.bandcamp.com/track/x",
	}}
	for link, want := range map[string]bool{
		"https://good.bandcamp.com/track/x": true, "https://old.bandcamp.com/track/x": true, "https://bad.bandcamp.com/track/x": false,
		"https://plain.bandcamp.com/track/x": false, "https://gone.bandcamp.com/track/x": false, "https://www.youtube.com/watch?v=aaaaaaaaaaa": true,
	} {
		if err := Stays(context.Background(), c, link); (err == nil) != want {
			t.Errorf("%s: %v", link, err)
		}
	}
}
