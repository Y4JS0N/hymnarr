package library

import (
	"math"
	"slices"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/match"
)

// Recorded finds a song by the id MusicBrainz gave its recording, or else by one
// of its codes in a file that has no id. It returns that code, as some codes
// belong to several recordings. Tags can be wrong, so the version and the length
// must fit too.
func (l *Library) Recorded(want match.Song, id string, codes []string) (path, code string, ok bool) {
	w := match.Prepare(want)
	closest := func(within float64, is func(i int) bool) int {
		at, off := -1, within
		for i, f := range l.Files {
			if !l.paths[f.Path] || l.prepared[i].Title == "" || f.Seconds <= 0 || !is(i) || !slices.Equal(l.prepared[i].Versions(), w.Versions()) {
				continue
			}
			if gap := math.Abs(f.Seconds - want.Seconds); gap < off || at < 0 && gap == off {
				at, off = i, gap
			}
		}
		return at
	}
	if at := closest(brainz.Close, func(i int) bool { return l.Files[i].Recording == id }); at >= 0 {
		return l.Files[at].Path, "", true
	}
	at := closest(2, func(i int) bool { return l.Files[i].Recording == "" && l.prepared[i].Code(codes) != "" })
	if at < 0 {
		return "", "", false
	}
	return l.Files[at].Path, l.prepared[at].Code(codes), true
}
