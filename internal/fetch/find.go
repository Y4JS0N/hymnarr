// Package fetch finds a song on YouTube, downloads it and writes its tags.
package fetch

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

type Searcher interface {
	Search(ctx context.Context, query, filter string) ([]ytmusic.Result, error)
	SearchAlbums(ctx context.Context, query string) ([]ytmusic.Result, error)
	Release(ctx context.Context, r ytmusic.Result) ([]ytmusic.Result, error)
}

// Found is the upload chosen for a song, and how sure the choice is.
type Found struct {
	ytmusic.Result
	Score float64 `json:"score"`
}

// ErrNoMatch means YouTube has no upload that is surely this song. If one is
// close enough to ask a person about, it comes with the error.
var ErrNoMatch = errors.New("no upload is surely this song")

// off is how many seconds an upload differs, and endless if that is unknown.
func off(want match.Song, r ytmusic.Result) float64 {
	if want.Seconds <= 0 || r.Seconds <= 0 {
		return math.Inf(1)
	}
	return math.Abs(want.Seconds - r.Seconds)
}

// Find looks among releases first and among plain uploads only after that,
// since a release has the studio sound and the right length. Uploads in not
// were turned down by a person. Of two that fit as well, it takes the one
// closer in length. The place on the album may be nil.
func Find(ctx context.Context, s Searcher, want match.Song, on *Place, not ...string) (Found, error) {
	w := match.Prepare(want)
	var near Found
	best := func(results []ytmusic.Result) (best Found, ok bool) {
		for _, r := range results {
			if slices.Contains(not, r.ID) {
				continue
			}
			have := match.Prepare(match.Song{Title: r.Title, Artists: r.Artists, Seconds: r.Seconds})
			if score := w.Score(have); score > best.Score || score == best.Score && score > 0 && off(want, r) < off(want, best.Result) {
				best = Found{r, score}
			}
			if score := w.Near(have); score > near.Score {
				near = Found{r, score}
			}
		}
		return best, best.Score >= match.Accept
	}

	full := strings.Join(append(slices.Clone(want.Artists), want.Title), " ")
	songs, err := s.Search(ctx, full, ytmusic.Songs)
	if err != nil {
		return Found{}, err
	}
	if f, ok := best(songs); ok {
		return f, nil
	}
	// The search may show only the sped up version of a single that has both.
	var opened []string
	for _, r := range songs {
		if r.Release == "" || len(opened) == 2 || slices.Contains(opened, r.Release) ||
			!w.Sibling(match.Prepare(match.Song{Title: r.Title, Artists: r.Artists})) {
			continue
		}
		opened = append(opened, r.Release)
		// Without the release the search below still goes on.
		if tracks, err := s.Release(ctx, r); err == nil {
			if f, ok := best(tracks); ok {
				return f, nil
			}
		}
	}
	if f, ok := on.find(ctx, s, not); ok {
		return f, nil
	}
	// Strangers upload songs without naming the artist, so the title is also
	// looked for on its own.
	for _, query := range []string{full, want.Title} {
		videos, err := s.Search(ctx, query, ytmusic.Videos)
		if err != nil {
			return Found{}, err
		}
		if f, ok := best(videos); ok {
			return f, nil
		}
	}
	return near, ErrNoMatch
}
