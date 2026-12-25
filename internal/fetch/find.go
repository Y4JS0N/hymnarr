// Package fetch finds a song on YouTube, downloads it and writes its tags.
package fetch

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
	"github.com/Y4JS0N/holyarrs-music-links/internal/ytmusic"
)

type Searcher interface {
	Search(ctx context.Context, query, filter string) ([]ytmusic.Result, error)
}

// Found is the upload chosen for a song, and how sure the choice is.
type Found struct {
	ytmusic.Result
	Score float64 `json:"score"`
}

// ErrNoMatch means YouTube has no upload that is surely this song. The best
// near miss comes with it, for a person to decide on.
var ErrNoMatch = errors.New("no upload is surely this song")

// Find looks among releases first and among plain uploads only after that,
// since a release has the studio sound and the right length. Uploads in not
// were turned down by a person.
func Find(ctx context.Context, s Searcher, want match.Song, not ...string) (Found, error) {
	w := match.Prepare(want)
	query := strings.Join(append(append([]string{}, want.Artists...), want.Title), " ")
	var near Found
	for _, filter := range []string{ytmusic.Songs, ytmusic.Videos} {
		results, err := s.Search(ctx, query, filter)
		if err != nil {
			return Found{}, err
		}
		var best Found
		for _, r := range results {
			if slices.Contains(not, r.ID) {
				continue
			}
			score := w.Score(match.Prepare(match.Song{Title: r.Title, Artists: r.Artists, Seconds: r.Seconds}))
			if score > best.Score {
				best = Found{r, score}
			}
		}
		if best.Score >= match.Accept {
			return best, nil
		}
		if best.Score > near.Score {
			near = best
		}
	}
	return near, ErrNoMatch
}
