package upload

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestName(t *testing.T) {
	known := NewArtists([]string{"Charli xcx", "Tate McRae", "Alizée", "Simon & Garfunkel", "Sia", "LP", "Frank Ocean", "Kanye West"})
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
		// In other languages.
		{"Tate McRae - Greedy (Video Oficial)", "Tate McRae", "Tate McRae", "Greedy", true},
		{"Alizée - Gourmandises [Clip Officiel]", "Alizée Officiel", "Alizée", "Gourmandises", true},
		{"Alizée - Gourmandises (En Direct) (Vidéo Officielle)", "Alizée", "Alizée", "Gourmandises (En Direct)", true},
		{"Alizée - Gourmandises (Kiko Remix Vídeo Oficial)", "x", "Alizée", "Gourmandises (Kiko Remix)", true},
		{"Alizée - Gourmandises | Ao Vivo | Letra", "x", "Alizée", "Gourmandises (Ao Vivo)", true},
		{"Gourmandises (Remix de Kiko)", "x", "Kiko", "Gourmandises (Remix de Kiko)", false},
		{"Alizée - Rivera (Banda Sonora Piano Version)", "Alizée", "Alizée", "Rivera (Banda Sonora Piano Version)", true},
		{"Marla - Rivera | Kiko Remix Estreno", "Marla", "Marla", "Rivera (Kiko Remix Estreno)", true},
		{"Marla - Rivera | Estreno En Vivo", "Marla", "Marla", "Rivera (Estreno En Vivo)", true},
		{"Marla - Rivera | Estreno 2020", "Marla", "Marla", "Rivera", true},
		{"Marla - Rivera (Lançamento 2020)", "Marla", "Marla", "Rivera", true},
		{"Rivera - Marla (Remix de 2019)", "x", "Rivera", "Marla (Remix de 2019)", false},
		{"Rivera - Marla (Edit de Radio)", "x", "Rivera", "Marla (Edit de Radio)", false},
		{"Rivera (Remix de 2019)", "x", "x", "Rivera (Remix de 2019)", false},
		{"Alizée - Gourmandises (Trilha Sonora Ao Vivo)", "Alizée", "Alizée", "Gourmandises (Trilha Sonora Ao Vivo)", true},
		// A guest in the library does not make the song an artist.
		{"LSD - Thunderclouds (Official Video) ft. Sia, Diplo, Labrinth", "SiaVEVO", "LSD", "Thunderclouds ft. Sia, Diplo, Labrinth", false},
		{"PALAYE ROYALE - Line It Up feat. LP (Official Music Video)", "Sumerian Records", "PALAYE ROYALE", "Line It Up feat. LP", false},
		{"Kanye West - No Church In The Wild ft. Frank Ocean, The-Dream", "x", "Kanye West", "No Church In The Wild ft. Frank Ocean, The-Dream", true},
		{"Wolves - Kanye West ft. Sia", "x", "Kanye West; Sia", "Wolves", true},
		// Behind the left name it does.
		{"Marla feat. Sia - Kanye West", "x", "Marla; Sia", "Kanye West", true},
		{"Marla feat. Sia - Flames", "x", "Marla; Sia", "Flames", true},
		{"Marla feat. Sia - Flames", "SiaVEVO", "Marla; Sia", "Flames", true},
		// A bar like a dash.
		{"Passenger | Let Her Go (Official Video)", "Passenger", "Passenger", "Let Her Go", true},
		{"Two Door Cinema Club | What You Know | Live", "Two Door Cinema Club", "Two Door Cinema Club", "What You Know (Live)", true},
		{"Passenger | Let Her Go (Acoustic)", "Passenger", "Passenger", "Let Her Go (Acoustic)", true},
		{"Passenger | Let Her Go (Someone Remix)", "Passenger", "Passenger", "Let Her Go (Someone Remix)", true},
		{"Passenger | Piano Man", "Passenger", "Passenger", "Piano Man", true},
		{"Passenger | Live Forever (Official Video)", "Passenger", "Passenger", "Live Forever", true},
		{"Passenger | Let Her Go - Live", "Passenger", "Passenger", "Let Her Go - Live", true},
		{"Passenger | Let Her Go – Live at the Park", "Passenger", "Passenger", "Let Her Go – Live at the Park", true},
		{"Passenger | Let Her Go - Official Video", "Passenger", "Passenger", "Let Her Go", true},
		{"Passenger | Long Live", "Passenger", "Passenger", "Long Live", true},
		{"Passenger | Cover Me", "Passenger", "Passenger", "Cover Me", true},
		{"Passenger | Live a Milano", "Passenger", "Passenger", "Passenger (Live a Milano)", false},
		{"Passenger | Live for BBC Radio", "Passenger", "Passenger", "Passenger (Live for BBC Radio)", false},
		{"Passenger | Live to Air", "Passenger", "Passenger", "Passenger (Live to Air)", false},
		{"Passenger | Live for the Night (Official Video)", "Passenger", "Passenger", "Live for the Night", true},
		{"Passenger | Live to Rise [Official Video]", "Passenger", "Passenger", "Live to Rise", true},
		{"Passenger | Live a Dream (Official Video)", "Passenger", "Passenger", "Live a Dream", true},
		{"Passenger | Live a Lot (Official Video)", "Passenger", "Passenger", "Live a Lot", true},
		{"Passenger | Live a Thousand Lives (Official Video)", "Passenger", "Passenger", "Live a Thousand Lives", true},
		{"Passenger | Live a New York", "Passenger", "Passenger", "Passenger (Live a New York)", false},
		{"Passenger | Live a New Orleans", "Passenger", "Passenger", "Passenger (Live a New Orleans)", false},
		{"Passenger | Live a New Way (Official Video)", "Passenger", "Passenger", "Live a New Way", true},
		{"Passenger | Live a New Beginning", "Passenger", "Passenger", "Live a New Beginning", true},
		{"miss you :( - Marla", "Marla", "Marla", "miss you :(", true},
		{"Passenger | Live for the Moment", "Passenger", "Passenger", "Live for the Moment", true},
		{"Passenger | Live at the Park – London", "Passenger", "Passenger", "Passenger (Live at the Park – London)", false},
		{"Passenger | Live at the Park", "Passenger", "Passenger", "Passenger (Live at the Park)", false},
		{"Passenger | Acoustic Version", "Passenger", "Passenger", "Passenger (Acoustic Version)", false},
		{"Passenger | Official Video", "Passenger", "Passenger", "Passenger", false},
		{"Rivera | Marla", "Marla", "Marla", "Rivera", false},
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
		"https://api-v2.soundcloud.com/tracks/102":                               "https://api-v2.soundcloud.com/tracks/102",
		"https://api-v2.soundcloud.com/me":                                       "",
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
	list, err = parseInfo([]byte(`{"_type":"playlist","id":"PL0123456789ab","title":"Album - Mix","entries":[{"id":"aaaaaaaaaaa","title":"One","uploader":"Band","duration":200,"url":"https://www.youtube.com/watch?v=aaaaaaaaaaa"}]}`), nil)
	if err != nil || list.Kind != "playlist" || list.Name != "Album - Mix" || list.Tracks[0].Album != "" {
		t.Errorf("a playlist that calls itself an album: %+v %v", list, err)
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

// The lists of other sites give no lengths, and SoundCloud's not even names.
func TestReadOtherSites(t *testing.T) {
	list, err := parseInfo([]byte(`{"_type":"playlist","id":"77","title":"Evening Set","entries":[
		{"_type":"url_transparent","ie_key":"Soundcloud","id":"101","album":"Evening Set","url":"https://soundcloud.com/nobody/first-song"},
		{"_type":"url_transparent","ie_key":"Soundcloud","id":"102","album":"Evening Set","url":"https://api-v2.soundcloud.com/tracks/102"},
		{"_type":"url","id":"9","title":"Set","url":"https://soundcloud.com/nobody/sets/evening-set"},
		{"_type":"url","id":"7","title":"S-Tier","url":"https://soundcloud.com/nobody/sets/s-tier"},
		{"_type":"url","id":"8","title":"All","url":"https://soundcloud.com/nobody/likes"}]}`), nil)
	if err != nil || len(list.Tracks) != 2 || list.Skipped != 3 {
		t.Fatalf("%+v %v", list, err)
	}
	if a := list.Tracks[0]; a.ID != "101" || a.Title != "" || a.Sure || a.Upload != "first-song" || a.Link != "https://soundcloud.com/nobody/first-song" {
		t.Errorf("%+v", a)
	}
	list, err = parseInfo([]byte(`{"_type":"playlist","id":"an-album","title":"An Album","entries":[
		{"_type":"url","ie_key":"Bandcamp","id":"301","title":"Opening","url":"https://nobody.bandcamp.com/track/opening"},
		{"_type":"url","title":"Other Album","url":"https://nobody.bandcamp.com/album/other-album"}]}`), nil)
	if err != nil || len(list.Tracks) != 1 || list.Tracks[0].Upload != "Opening" || list.Tracks[0].Sure {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := One([]byte(`{"id":"301","title":"Opening","webpage_url":"https://nobody.bandcamp.com/track/opening"}`), nil); err == nil {
		t.Error("a song without a length was taken")
	}
}

func TestReadAsksYtdlp(t *testing.T) {
	const list = `echo '{"_type":"playlist","id":"PL","title":"Mix","entries":[{"id":"aaaaaaaaaaa","title":"Band - One","duration":100,"url":"https://www.youtube.com/watch?v=aaaaaaaaaaa"}]}'`
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	read := func(script string) (List, error) {
		if err := os.WriteFile(filepath.Join(dir, "yt-dlp"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return Read(context.Background(), "https://www.youtube.com/playlist?list=PL0123456789abcdefABCDEF", nil)
	}
	if l, err := read(list); err != nil || len(l.Tracks) != 1 {
		t.Errorf("a whole list: %+v %v", l, err)
	}
	quiet := `case "$*" in *--no-warnings*) ;; *) echo "WARNING: [youtube:tab] Incomplete data received. Giving up after 3 retries" >&2;; esac; `
	if l, err := read(quiet + list); !errors.Is(err, ErrPart) || len(l.Tracks) != 1 {
		t.Errorf("a list that ends early: %+v %v", l, err)
	}
	if _, err := read("kill -9 $$"); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Errorf("without a word: %v", err)
	}
}

func TestRefusals(t *testing.T) {
	for text, want := range map[string]error{
		"ERROR: [youtube] x: Sign in to confirm you're not a bot":                      ErrRefused,
		"ERROR: [Bandcamp:album] x: Got client challenge webpage response with chrome": ErrSite,
	} {
		if err := Reason(text); err != want {
			t.Errorf("%s: %v", text, err)
		}
	}
	if err := Reason("ERROR: offline"); errors.Is(err, ErrRefused) {
		t.Error("any error counts as a refusal")
	}
}
