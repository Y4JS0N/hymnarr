package genre

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
)

func TestOf(t *testing.T) {
	for _, c := range []struct{ name, title, others, deezer, want string }{
		{"the title wins", "Stay (Hardstyle Remix)", "Pop", "Pop", "Hardstyle"},
		{"a remix alone says nothing", "Stay (DJ Remix)", "Pop", "Rock", "Pop"},
		{"other songs before Deezer", "Stay", "Rap/Hip Hop;Hip-Hop;Pop", "Rock", "Hip Hop;Pop"},
		{"Deezer last", "Stay", "Music;", "Electro;R&B", "Electronic;R&B"},
		{"lists in one field", "Stay", "German Rap,Hip-Hop;Synth  pop", "", "Deutschrap;Hip Hop;Synth-Pop"},
		{"no more than three", "Stay", "A;B;C;D", "", "A;B;C"},
		{"nothing known", "Stay", "", "", ""},
	} {
		got := strings.Join(Of(c.title, strings.Split(c.others, ";"), func() []string { return strings.Split(c.deezer, ";") }), ";")
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDeezer(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/track/isrc:KNOWN":
			w.Write([]byte(`{"id":1,"album":{"id":7}}`))
		case "/album/7":
			w.Write([]byte(`{"genres":{"data":[{"name":"Rap/Hip Hop"}]}}`))
		default:
			w.Write([]byte(`{"error":{"message":"no data"}}`))
		}
	}))
	defer s.Close()
	d := &Deezer{HTTP: s.Client(), Base: s.URL}
	for isrc, want := range map[string]string{"KNOWN": "Rap/Hip Hop", "OTHER": "", "": ""} {
		got, err := d.Genres(context.Background(), spotify.Track{ISRC: isrc})
		if err != nil || strings.Join(got, ";") != want {
			t.Errorf("%q: got %q, %v", isrc, got, err)
		}
	}
}
