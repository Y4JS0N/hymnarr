// Package genre finds the genres of a song without an account anywhere: from
// its own title, from the artist's other songs and from Deezer.
package genre

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
)

// Most is how many genres a song gets.
const Most = 3

// one gives the many spellings of a genre a single one. Everything else keeps
// its own.
var one = map[string]string{
	"hiphop": "Hip Hop", "raphiphop": "Hip Hop", "hiphoprap": "Hip Hop",
	"germanrap": "Deutschrap", "deutschrap": "Deutschrap", "germanhiphop": "Deutschrap",
	"electro": "Electronic", "electronica": "Electronic", "electronic": "Electronic", "elektro": "Electronic",
	"randb": "R&B", "rb": "R&B", "rnb": "R&B", "rbsoul": "R&B",
	"synthpop": "Synth-Pop", "dancepop": "Dance-Pop", "dancepunk": "Dance-Punk",
	"filmsgames": "Soundtrack", "filmscores": "Soundtrack", "soundtracks": "Soundtrack",
}

// nothing says no more than that it is music, or is a site's own category.
var nothing = regexp.MustCompile(`(?i)^(|music|musik|other|unknown|genre|misc|none|entertainment|people & blogs|gaming|comedy|\(?\d+\)?)$`)

// parts splits lists that programs write into one field.
var parts = regexp.MustCompile(`\s*[/,;|]\s*`)

// Clean takes lists apart, drops empty words and gives each genre one spelling.
func Clean(raw []string) []string {
	var out []string
	for _, r := range raw {
		names := []string{strings.Join(strings.Fields(r), " ")}
		if one[match.Fold(names[0])] == "" {
			names = parts.Split(names[0], -1)
		}
		for _, n := range names {
			n = strings.TrimSpace(n)
			if nothing.MatchString(n) {
				continue
			}
			if o := one[match.Fold(n)]; o != "" {
				n = o
			}
			if !slices.ContainsFunc(out, func(o string) bool { return match.Fold(o) == match.Fold(n) }) {
				out = append(out, n)
			}
		}
	}
	return out
}

// styles are the versions of a song that change its genre: a hardstyle remix
// of a pop song is no pop song.
var styles = map[string]string{"hardstyle": "Hardstyle", "techno": "Techno"}

// Of joins what is known. The title's own words come first; without them the
// artist's other songs decide, and Deezer is asked only when there are none.
func Of(title string, others []string, ask func() []string) []string {
	var out []string
	for _, k := range match.Kinds(title) {
		if s := styles[k]; s != "" {
			out = append(out, s)
		}
	}
	if len(out) > 0 {
		return out
	}
	if out = Clean(others); len(out) == 0 {
		out = Clean(ask())
	}
	return out[:min(len(out), Most)]
}

// Deezer looks songs up by their recording code, which leaves no doubt.
type Deezer struct {
	HTTP *http.Client
	Base string // for tests; empty means Deezer
}

func (d *Deezer) Genres(ctx context.Context, t spotify.Track) ([]string, error) {
	if t.ISRC == "" {
		return nil, nil
	}
	var song struct {
		Album struct {
			ID int64 `json:"id"`
		} `json:"album"`
	}
	if err := d.get(ctx, "/track/isrc:"+url.PathEscape(t.ISRC), &song); err != nil || song.Album.ID == 0 {
		return nil, err
	}
	var album struct {
		Genres struct {
			Data []struct {
				Name string `json:"name"`
			} `json:"data"`
		} `json:"genres"`
	}
	if err := d.get(ctx, fmt.Sprintf("/album/%d", song.Album.ID), &album); err != nil {
		return nil, err
	}
	var out []string
	for _, g := range album.Genres.Data {
		out = append(out, g.Name)
	}
	return out, nil
}

func (d *Deezer) get(ctx context.Context, path string, to any) error {
	base := d.Base
	if base == "" {
		base = "https://api.deezer.com"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+path, nil)
	if err != nil {
		return err
	}
	res, err := d.HTTP.Do(req)
	if err != nil {
		return errors.New("cannot reach Deezer")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Deezer answered %d", res.StatusCode)
	}
	// A song it does not know is an answer with an error inside, which reads
	// as a song without an album.
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(to)
}
