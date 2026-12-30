// Package spotify reads track lists from Spotify's web API. It never touches
// audio: Spotify only says which songs a playlist, album, artist or track holds.
package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Client struct {
	ID, Secret string
	HTTP       *http.Client
	API, Auth  string // for tests; empty means Spotify

	mu      sync.Mutex
	token   string
	expires time.Time
	albums  map[string][]track // songs by album, see onAlbum
	codes   map[string]string  // ISRCs by song
}

// Track is one song as Spotify describes it.
type Track struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Artists     []string `json:"artists"`
	Album       string   `json:"album"`
	AlbumID     string   `json:"album_id,omitempty"`
	AlbumArtist string   `json:"album_artist"`
	Date        string   `json:"date"`
	Number      int      `json:"number"`
	Disc        int      `json:"disc"`
	Seconds     float64  `json:"seconds"`
	ISRC        string   `json:"isrc"`
	Cover       string   `json:"cover"`
	// Recording is the id MusicBrainz gave it, if it was asked. Spotify does not know it.
	Recording string `json:"recording,omitempty"`
}

// List is what a link stands for.
type List struct {
	Kind   string  `json:"kind"`
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Tracks []Track `json:"tracks"`
	// Skipped counts entries that are no songs, such as podcasts and local files.
	Skipped int `json:"skipped"`
}

var link = regexp.MustCompile(`^https://open\.spotify\.com/(?:intl-[a-z]+/)?(track|album|artist|playlist)/([A-Za-z0-9]{10,40})(?:[?#].*)?$`)

// Parse splits a Spotify link. ok is false for anything else.
func Parse(raw string) (kind, id string, ok bool) {
	m := link.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

type image struct {
	URL   string `json:"url"`
	Width int    `json:"width"`
}
type named struct {
	Name string `json:"name"`
}
type album struct {
	ID      string  `json:"id"`
	Type    string  `json:"album_type"`
	Name    string  `json:"name"`
	Date    string  `json:"release_date"`
	Songs   int     `json:"total_tracks"`
	Artists []named `json:"artists"`
	Images  []image `json:"images"`
}
type track struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	Local    bool    `json:"is_local"`
	Name     string  `json:"name"`
	Artists  []named `json:"artists"`
	Album    *album  `json:"album"`
	Number   int     `json:"track_number"`
	Disc     int     `json:"disc_number"`
	MS       float64 `json:"duration_ms"`
	External struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
}

func (t track) out(a *album) Track {
	if t.Album != nil {
		a = t.Album
	}
	o := Track{ID: t.ID, Title: t.Name, Number: t.Number, Disc: t.Disc, Seconds: t.MS / 1000, ISRC: t.External.ISRC}
	for _, x := range t.Artists {
		o.Artists = append(o.Artists, x.Name)
	}
	if a != nil {
		o.Album, o.AlbumID, o.Date = a.Name, a.ID, a.Date
		if len(a.Artists) > 0 {
			o.AlbumArtist = a.Artists[0].Name
		}
		best := -1
		for _, i := range a.Images {
			if i.Width > best {
				best, o.Cover = i.Width, i.URL
			}
		}
	}
	return o
}

// Read lists the songs behind a link. A page that cannot be read is an error:
// a short list must never look like a whole playlist.
func (c *Client) Read(ctx context.Context, raw string) (List, error) {
	kind, id, ok := Parse(raw)
	if !ok {
		return List{}, errors.New("not a Spotify track, album, artist or playlist link")
	}
	l := List{Kind: kind, ID: id}
	switch kind {
	case "track":
		var t track
		if err := c.get(ctx, "/tracks/"+id, &t); err != nil {
			return List{}, err
		}
		l.Name, l.Tracks = t.Name, []Track{t.out(nil)}
		return l, nil
	case "album":
		var a album
		if err := c.get(ctx, "/albums/"+id, &a); err != nil {
			return List{}, err
		}
		l.Name = a.Name
		var songs []track
		if err := pages(ctx, c, "/albums/"+id+"/tracks?limit=50", func(t track) { songs = append(songs, t) }); err != nil {
			return List{}, err
		}
		// The album is good without the ISRCs too.
		if err := c.complete(ctx, songs); err != nil && ctx.Err() != nil {
			return List{}, err
		}
		for _, t := range songs {
			l.add(t, &a)
		}
		return l, nil
	case "artist":
		return c.artist(ctx, id)
	}
	var p named
	if err := c.get(ctx, "/playlists/"+id+"?fields=name", &p); err != nil {
		return List{}, err
	}
	l.Name = p.Name
	// Spotify moved the songs from /tracks to /items, and each from "track" to "item".
	err := pages(ctx, c, "/playlists/"+id+"/items?limit=50", func(e struct {
		Item  *track `json:"item"`
		Track *track `json:"track"`
	}) {
		t := e.Item
		if t == nil {
			t = e.Track
		}
		if t == nil {
			l.Skipped++
			return
		}
		l.add(*t, nil)
	})
	return l, err
}

func (l *List) add(t track, a *album) {
	if t.Local || t.ID == "" || t.Name == "" || (t.Type != "" && t.Type != "track") {
		l.Skipped++
		return
	}
	l.Tracks = append(l.Tracks, t.out(a))
}

func pages[T any](ctx context.Context, c *Client, path string, each func(T)) error {
	total, seen := -1, 0
	for {
		var page struct {
			Items []T `json:"items"`
			Total int `json:"total"`
		}
		page.Total = -1
		sep := "&offset="
		if err := c.get(ctx, path+sep+strconv.Itoa(seen), &page); err != nil {
			return err
		}
		if total < 0 {
			total = page.Total
		}
		if page.Total < 0 || page.Total != total {
			return errors.New("Spotify's list changed while it was read")
		}
		for _, i := range page.Items {
			each(i)
		}
		seen += len(page.Items)
		if seen >= page.Total {
			return nil
		}
		if len(page.Items) == 0 {
			return fmt.Errorf("Spotify sent %d of %d songs", seen, total)
		}
	}
}

// status is an answer other than 200.
type status int

func (s status) Error() string {
	if s == http.StatusNotFound {
		return "Spotify doesn't know this link, or it is private"
	}
	return fmt.Sprintf("Spotify answered %d", int(s))
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	base := c.API
	if base == "" {
		base = "https://api.spotify.com/v1"
	}
	renewed := false
	for try := 0; ; try++ {
		token, err := c.auth(ctx)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", base+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := c.HTTP.Do(req)
		if err != nil {
			return errors.New("cannot reach Spotify")
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		res.Body.Close()
		switch {
		case err != nil:
			return errors.New("Spotify's answer broke off")
		case res.StatusCode == 200:
			return json.Unmarshal(body, out)
		case res.StatusCode == 401 && !renewed:
			// The token ended early, or the computer slept and the clock for it
			// stood still.
			renewed = true
			c.mu.Lock()
			if c.token == token {
				c.expires = time.Time{}
			}
			c.mu.Unlock()
		case (res.StatusCode == 429 || res.StatusCode >= 500) && try < 4:
			wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			// With the quota used up, asking again soon is no use.
			if wait > 120 || res.StatusCode == 429 && strings.Contains(string(body), `"QUOTA_EXCEEDED"`) {
				return fmt.Errorf("Spotify asks to wait %d seconds", wait)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(max(wait, 1<<try)) * time.Second):
			}
		default:
			return status(res.StatusCode)
		}
	}
}

func (c *Client) auth(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.token, nil
	}
	if c.ID == "" || c.Secret == "" {
		return "", errors.New("set the Spotify client ID and secret first")
	}
	at := c.Auth
	if at == "" {
		at = "https://accounts.spotify.com/api/token"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", at, strings.NewReader(url.Values{"grant_type": {"client_credentials"}}.Encode()))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(c.ID, c.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", errors.New("cannot reach Spotify")
	}
	defer res.Body.Close()
	var t struct {
		Token string `json:"access_token"`
		In    int    `json:"expires_in"`
	}
	switch res.StatusCode {
	case 200:
	case 400, 401, 403:
		return "", errors.New("Spotify refused the client ID and secret")
	default:
		return "", fmt.Errorf("Spotify answered %d", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t) != nil || t.Token == "" {
		return "", errors.New("Spotify's answer broke off")
	}
	c.token, c.expires = t.Token, time.Now().Add(time.Duration(t.In-60)*time.Second)
	return c.token, nil
}
