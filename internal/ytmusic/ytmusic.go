// Package ytmusic searches YouTube Music the way its own web page does, with
// no account. Unlike a plain video search the results name the artists, the
// album and the length, which is what telling two versions apart needs.
package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/upload"
)

type Client struct {
	HTTP *http.Client
	Base string // for tests; empty means YouTube Music
}

type Result struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Album   string   `json:"album"`
	Release string   `json:"-"` // for Client.Release; empty for plain uploads
	Seconds float64  `json:"seconds"`
	Video   bool     `json:"video"` // an upload, not a release
	Place   int      `json:"-"`     // on the release, counted from 1; only from Client.Release
}

// The filters of the page's own Songs, Videos and Albums buttons.
const (
	Songs  = "EgWKAQIIAWoKEAkQBRAKEAMQBA=="
	Videos = "EgWKAQIQAWoKEAkQChAFEAMQBA=="
	Albums = "EgWKAQIYAWoKEAkQChAFEAMQBA=="
)

func (c *Client) Search(ctx context.Context, query, filter string) ([]Result, error) {
	var out []Result
	rows, named, playable := 0, 0, 0
	err := c.ask(ctx, "search", map[string]any{"query": query, "params": filter}, func(item map[string]any) {
		rows++
		r, ok := read(item)
		if r.Title != "" {
			named++
			if r.ID != "" {
				playable++
			}
		}
		if ok {
			r.Video = filter == Videos
			out = append(out, r)
		}
	})
	// Rows without a single name, or several songs without a single length, mean
	// that the page has changed, and "no match" would put each song off for a
	// week. Less than that can be songs that are not for sale.
	if err == nil && filter == Songs && len(out) == 0 && (rows > 0 && named == 0 || playable > 2) {
		err = errors.New("YouTube Music has changed its answers, so the helper needs an update")
	}
	return out, err
}

// SearchAlbums finds albums. Its results have no ID, but a Release to open.
func (c *Client) SearchAlbums(ctx context.Context, query string) ([]Result, error) {
	var out []Result
	err := c.ask(ctx, "search", map[string]any{"query": query, "params": Albums}, func(item map[string]any) {
		r, _ := read(item)
		r.Release, _ = at(item, "navigationEndpoint", "browseEndpoint", "browseId").(string)
		if r.Album = r.Title; r.Title != "" && strings.HasPrefix(r.Release, "MPRE") {
			out = append(out, r)
		}
	})
	return out, err
}

// Release lists the songs of the album or single that r is on. The search
// leaves some of them out.
func (c *Client) Release(ctx context.Context, r Result) ([]Result, error) {
	var out []Result
	place := 0
	err := c.ask(ctx, "browse", map[string]any{"browseId": r.Release}, func(item map[string]any) {
		t, _ := read(item)
		place++ // also for a song that cannot be played
		t.Place = place
		t.Album, t.Release = r.Album, r.Release
		if len(t.Artists) == 0 {
			t.Artists = r.Artists // only named where they differ from the album's
		}
		text, _ := at(item, "fixedColumns", 0, "musicResponsiveListItemFixedColumnRenderer", "text", "runs", 0, "text").(string)
		if s, ok := seconds(text); ok {
			t.Seconds = s
		}
		if t.ID != "" && t.Title != "" && t.Seconds > 0 {
			out = append(out, t)
		}
	})
	return out, err
}

func (c *Client) ask(ctx context.Context, page string, body map[string]any, each func(map[string]any)) error {
	base := c.Base
	if base == "" {
		base = "https://music.youtube.com"
	}
	body["context"] = map[string]any{"client": map[string]any{
		"clientName": "WEB_REMIX", "clientVersion": version(time.Now()), "hl": "en"}}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/youtubei/v1/"+page+"?prettyPrint=false", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://music.youtube.com")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return errors.New("cannot reach YouTube Music")
	}
	defer res.Body.Close()
	if res.StatusCode == 403 || res.StatusCode == 429 {
		return upload.ErrRefused
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("YouTube Music answered %d", res.StatusCode)
	}
	var tree any
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&tree); err != nil {
		return errors.New("YouTube Music sent something unreadable")
	}
	walk(tree, each)
	return nil
}

// version names a build of the web page; it answers 404 to one that never was.
// The digits around the date are not part of the layout: Go would read them as
// a month.
func version(now time.Time) string {
	return "1." + now.UTC().Format("20060102") + ".01.00"
}

// walk visits each result row, wherever the page's layout puts it.
func walk(v any, each func(map[string]any)) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			walk(e, each)
		}
	case map[string]any:
		if row, ok := x["musicResponsiveListItemRenderer"].(map[string]any); ok {
			each(row)
			return
		}
		for _, e := range x {
			walk(e, each)
		}
	}
}

func at(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			l, _ := v.([]any)
			if k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

var length = regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{2})$`)

func seconds(text string) (float64, bool) {
	m := length.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi("0" + m[1])
	min, _ := strconv.Atoi(m[2])
	s, _ := strconv.Atoi(m[3])
	return float64(h*3600 + min*60 + s), true
}

func read(row map[string]any) (Result, bool) {
	column := func(i int) []any {
		l, _ := at(row, "flexColumns", i, "musicResponsiveListItemFlexColumnRenderer", "text", "runs").([]any)
		return l
	}
	var r Result
	for _, run := range column(0) {
		t, _ := at(run, "text").(string)
		r.Title += t
	}
	r.ID, _ = at(row, "playlistItemData", "videoId").(string)
	var loose []string
	for _, run := range column(1) {
		text, _ := at(run, "text").(string)
		kind, _ := at(run, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType").(string)
		long, ok := seconds(text)
		switch {
		case ok:
			r.Seconds = long
		case kind == "MUSIC_PAGE_TYPE_ALBUM":
			r.Album = text
			r.Release, _ = at(run, "navigationEndpoint", "browseEndpoint", "browseId").(string)
		case kind == "MUSIC_PAGE_TYPE_ARTIST" || kind == "MUSIC_PAGE_TYPE_USER_CHANNEL":
			r.Artists = append(r.Artists, text)
		case strings.Trim(text, " •,&") != "" && text != "Song" && text != "Video" && text != "Album" && text != "Single" && text != "EP":
			loose = append(loose, text)
		}
	}
	if len(r.Artists) == 0 && len(loose) > 0 {
		r.Artists = loose[:1] // small artists have no page to link to
	}
	return r, r.ID != "" && r.Title != "" && r.Seconds > 0
}
