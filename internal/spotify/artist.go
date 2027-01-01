package spotify

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/match"
)

// batch is how many songs are asked for at once.
const batch = 50

// pause keeps songs asked for one by one below Spotify's rate limit.
const pause = 100 * time.Millisecond

// artist lists the songs on an artist's own albums and singles, each recording
// once. Albums come before singles, so a song that is on both is the album's,
// and older ones before newer ones, so a reissue does not take over the songs.
func (c *Client) artist(ctx context.Context, id string) (List, error) {
	var a named
	if err := c.get(ctx, "/artists/"+id, &a); err != nil {
		return List{}, err
	}
	var albums []album
	seen := map[string]bool{}
	// Spotify refuses more than 10 a page here.
	err := pages(ctx, c, "/artists/"+id+"/albums?include_groups=album,single&limit=10", func(x album) {
		albums = append(albums, x)
		seen[x.ID] = true
	})
	if err != nil {
		return List{}, err
	}
	// One that comes twice means the pages moved, so another may be missing.
	if len(seen) != len(albums) || seen[""] {
		return List{}, errors.New("Spotify's list of albums changed while it was read")
	}
	slices.SortFunc(albums, func(a, b album) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.Date, b.Date), strings.Compare(a.ID, b.ID))
	})
	l := List{Kind: "artist", ID: id, Name: a.Name}
	var songs []track
	for i := range albums {
		on, err := c.onAlbum(ctx, albums[i])
		if err != nil {
			return List{}, err
		}
		for _, t := range on {
			t.Album = &albums[i]
			songs = append(songs, t)
		}
	}
	if err := c.complete(ctx, songs); err != nil {
		return List{}, err
	}
	for _, t := range songs {
		l.add(t, nil)
	}
	l.Tracks = once(l.Tracks)
	return l, nil
}

func rank(a album) int {
	if a.Type == "album" {
		return 0
	}
	return 1
}

// onAlbum lists the songs on an album. Spotify allows an app only so much, and
// albums hardly change, so each is read once as long as the client lives.
func (c *Client) onAlbum(ctx context.Context, a album) ([]track, error) {
	key := fmt.Sprint(a.ID, " ", a.Songs, " ", a.Date)
	c.mu.Lock()
	songs, ok := c.albums[key]
	c.mu.Unlock()
	if ok {
		return songs, nil
	}
	if err := pages(ctx, c, "/albums/"+a.ID+"/tracks?limit=50", func(t track) { songs = append(songs, t) }); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.albums == nil {
		c.albums = map[string][]track{}
	}
	c.albums[key] = songs
	return songs, nil
}

// Album lists all songs on the album t is on.
func (c *Client) Album(ctx context.Context, t Track) ([]Track, error) {
	if t.AlbumID == "" { // read by a version that did not keep it
		return nil, nil
	}
	songs, err := c.onAlbum(ctx, album{ID: t.AlbumID})
	var code status
	if errors.As(err, &code) && code == http.StatusNotFound {
		err = nil // Spotify has the album no more, which is an answer too
	}
	l := List{}
	for _, s := range songs {
		l.add(s, &album{ID: t.AlbumID, Name: t.Album, Date: t.Date, Artists: []named{{t.AlbumArtist}}})
	}
	return l.Tracks, err
}

// complete adds the ISRC, which an album's list of songs leaves out. The quota
// counts every song asked for, so the answers are kept too.
func (c *Client) complete(ctx context.Context, songs []track) error {
	var ids []string
	c.mu.Lock()
	for _, t := range songs {
		if _, ok := c.codes[t.ID]; !ok && t.ID != "" {
			ids = append(ids, t.ID)
		}
	}
	c.mu.Unlock()
	err := c.learn(ctx, ids)
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range songs {
		songs[i].External.ISRC = c.codes[songs[i].ID]
	}
	return err
}

// learn asks for the ISRCs of songs.
func (c *Client) learn(ctx context.Context, ids []string) error {
	single := false
	var code status
	for part := range slices.Chunk(ids, batch) {
		if !single {
			err := c.several(ctx, part)
			// Spotify took this request away from newer apps, which must ask song by song.
			if single = errors.As(err, &code) && (code == http.StatusForbidden || code == http.StatusNotFound || code == http.StatusGone); !single {
				if err != nil {
					return err
				}
				continue
			}
		}
		for _, id := range part {
			var t track
			err := c.get(ctx, "/tracks/"+id, &t)
			if errors.As(err, &code) && code == http.StatusNotFound {
				err = nil // on the album, but not for sale; as null in several
			}
			if err != nil {
				return err
			}
			c.keep(id, t.External.ISRC)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
	}
	return nil
}

func (c *Client) several(ctx context.Context, ids []string) error {
	var full struct {
		Tracks []*track `json:"tracks"`
	}
	if err := c.get(ctx, "/tracks?ids="+strings.Join(ids, ","), &full); err != nil {
		return err
	}
	if len(full.Tracks) != len(ids) {
		return fmt.Errorf("Spotify sent %d of %d songs", len(full.Tracks), len(ids))
	}
	for i, t := range full.Tracks {
		// null stands for a song not for sale. It stays, without an ISRC.
		if t != nil {
			c.keep(ids[i], t.External.ISRC)
		}
	}
	return nil
}

func (c *Client) keep(id, isrc string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.codes == nil {
		c.codes = map[string]string{}
	}
	c.codes[id] = isrc
}

// once keeps the first entry of every recording.
func once(songs []Track) []Track {
	var out []Track
	var kept []match.Prepared
	codes := map[string]bool{} // also of entries left out
	for _, t := range songs {
		p := match.Prepare(match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds, ISRC: t.ISRC})
		code := strings.ToUpper(t.ISRC)
		if !codes[code] && !slices.ContainsFunc(kept, func(k match.Prepared) bool { return same(p, k) }) {
			out, kept = append(out, t), append(kept, p)
		}
		codes[code] = code != ""
	}
	return out
}

// same compares names. It is stricter than what will do for a download: a song
// missing from the list is worse than one that is there twice.
func same(a, b match.Prepared) bool {
	if math.Abs(a.Seconds-b.Seconds) > 2 {
		return false
	}
	// Two remixes can have nearly the same name.
	if match.IsVersion(a.Title) && match.Fold(a.Title) != match.Fold(b.Title) {
		return false
	}
	// Only the same name, version and artist score a full 1.
	return max(a.Score(b), b.Score(a)) == 1
}
