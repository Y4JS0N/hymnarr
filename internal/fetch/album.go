package fetch

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

// Place is a song on its album, with the other songs of it that are known.
type Place struct {
	Song   spotify.Track
	Beside []spotify.Track
}

func song(t spotify.Track) match.Song {
	return match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds}
}

// find looks for a song whose title is written in a way no rule knows. When the
// other songs of the album are all where they should be, the one in this song's
// place with its length is this song.
func (p *Place) find(ctx context.Context, s Searcher, not []string) (Found, bool) {
	if p == nil || p.Song.Album == "" || p.Song.Number <= 0 || p.Song.Seconds <= 0 || len(p.Song.Artists) == 0 {
		return Found{}, false
	}
	var beside []spotify.Track
	for _, t := range p.Beside {
		if t.Album == p.Song.Album && t.AlbumArtist == p.Song.AlbumArtist && t.Date == p.Song.Date && t.Number > 0 && t.Number != p.Song.Number && max(t.Disc, 1) == max(p.Song.Disc, 1) {
			beside = append(beside, t)
		}
	}
	if len(beside) < 3 {
		return Found{}, false
	}
	artist := cmp.Or(p.Song.AlbumArtist, p.Song.Artists[0])
	// Without the album the search for videos still goes on.
	albums, _ := s.SearchAlbums(ctx, artist+" "+p.Song.Album)
	want, opened := match.Prepare(match.Song{Title: p.Song.Album, Artists: []string{artist}}), 0
	for _, a := range albums {
		if opened == 2 {
			break
		}
		if want.Score(match.Prepare(match.Song{Title: a.Title, Artists: a.Artists})) < match.Accept {
			continue
		}
		opened++
		tracks, err := s.Release(ctx, a)
		if err != nil {
			continue
		}
		if r, ok := inPlace(p.Song, beside, tracks); ok && !slices.Contains(not, r.ID) {
			return Found{r, 0.9}, true
		}
	}
	return Found{}, false
}

// inPlace compares the track lists and returns the one in the song's place.
func inPlace(want spotify.Track, beside []spotify.Track, tracks []ytmusic.Result) (ytmusic.Result, bool) {
	have := make([]match.Prepared, len(tracks))
	for i, t := range tracks {
		have[i] = match.Prepare(match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds})
	}
	// On a second disc, or behind a bonus song, all numbers are off by the same.
	shifts, taken := map[int]int{}, map[int]bool{}
	for _, b := range beside {
		w, at, best := match.Prepare(song(b)), -1, 0.0
		for i := range tracks {
			if s := w.Score(have[i]); s >= match.Accept && s > best && math.Abs(b.Seconds-tracks[i].Seconds) <= 3 {
				at, best = i, s
			}
		}
		if at >= 0 {
			shifts[tracks[at].Place-b.Number]++
			taken[at] = true
		}
	}
	shift, agree := 0, 0
	for by, n := range shifts {
		if n > agree {
			shift, agree = by, n
		}
	}
	if agree < 3 || agree*5 < len(beside)*4 {
		return ytmusic.Result{}, false
	}
	// The album may have another order there. A song with the wanted name is the
	// song, and if its length is wrong, the one in its place still is not.
	w, named, best := match.Prepare(song(want)), -1, 0.0
	for i := range tracks {
		if s := w.Score(have[i]); !taken[i] && s >= match.Accept && s > best {
			named, best = i, s
		}
	}
	if named >= 0 {
		return tracks[named], true
	}
	i := slices.IndexFunc(tracks, func(t ytmusic.Result) bool { return t.Place == want.Number+shift })
	if i < 0 || taken[i] || math.Abs(want.Seconds-tracks[i].Seconds) > 2 {
		return ytmusic.Result{}, false
	}
	alike, ok := w.SameVersion(have[i])
	for j := range tracks {
		if other, _ := w.SameVersion(have[j]); j != i && other >= 0.85 && other > alike {
			return ytmusic.Result{}, false
		}
	}
	// Two editions may have different songs in one place. A name with nothing in
	// common, as in another alphabet, needs most of the album to agree.
	if !ok || alike < 0.5 && (agree < len(beside) || agree*2 < len(tracks)) {
		return ytmusic.Result{}, false
	}
	return tracks[i], true
}
