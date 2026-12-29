package fetch

import (
	"cmp"
	"context"
	"slices"

	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

// Place is a song on its album, with the other songs of it that are known.
type Place struct {
	Song   spotify.Track
	Beside []spotify.Track
	// All asks for the whole album, if too few songs of it are known. It may be nil.
	All func(ctx context.Context, t spotify.Track) ([]spotify.Track, error)
}

// near are the other songs on the same disc of the same album.
func (p *Place) near(songs []spotify.Track) (out []spotify.Track) {
	for _, t := range songs {
		if t.Album == p.Song.Album && t.AlbumArtist == p.Song.AlbumArtist && t.Date == p.Song.Date && t.Number > 0 && t.Number != p.Song.Number && max(t.Disc, 1) == max(p.Song.Disc, 1) {
			out = append(out, t)
		}
	}
	return out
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
	beside := p.near(p.Beside)
	if len(beside) < 3 && p.All != nil {
		// Without the list the search for videos still goes on.
		all, _ := p.All(ctx, p.Song)
		beside = p.near(all)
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
		if r, ok := p.in(ctx, beside, tracks); ok && !slices.Contains(not, r.ID) {
			return Found{r, 0.9}, true
		}
	}
	return Found{}, false
}

// in compares the track lists and returns the one in the song's place.
func (p *Place) in(ctx context.Context, beside []spotify.Track, tracks []ytmusic.Result) (ytmusic.Result, bool) {
	have, places := make([]match.Prepared, len(tracks)), make([]int, len(tracks))
	for i, t := range tracks {
		have[i] = match.Prepare(match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds})
		places[i] = t.Place
	}
	placed := func(songs []spotify.Track) (out []match.Placed) {
		for _, b := range songs {
			out = append(out, match.Placed{Song: song(b), Place: b.Number})
		}
		return out
	}
	whole := func() []match.Placed {
		if p.All == nil {
			return nil
		}
		all, _ := p.All(ctx, p.Song)
		out := placed(p.near(all))
		for _, t := range all {
			if max(t.Disc, 1) != max(p.Song.Disc, 1) {
				out = append(out, match.Placed{Song: song(t)})
			}
		}
		return out
	}
	i := match.InPlace(match.Placed{Song: song(p.Song), Place: p.Song.Number}, placed(beside), have, places, false, whole)
	if i < 0 {
		return ytmusic.Result{}, false
	}
	return tracks[i], true
}
