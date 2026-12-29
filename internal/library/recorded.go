package library

import (
	"math"
	"slices"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/match"
)

// Recording is the id MusicBrainz gave the song at path, if its tags have one.
func (l *Library) Recording(path string) string {
	for _, f := range slices.Backward(l.Files) {
		if f.Path == path {
			return f.Recording
		}
	}
	return ""
}

// Recorded finds a song by what MusicBrainz says about it: the id of the
// recording, or one of its codes. Tags can be wrong, so the version and the
// length must fit too.
func (l *Library) Recorded(want match.Song, id string, codes []string) (string, bool) {
	w := match.Prepare(want)
	at, off := -1, 0.0
	for i, f := range l.Files {
		have := &l.prepared[i]
		if !l.paths[f.Path] || have.Title == "" || f.Recording != id && !have.HasCode(codes) {
			continue
		}
		gap := math.Abs(f.Seconds - want.Seconds)
		if f.Seconds <= 0 || gap > brainz.Close || !slices.Equal(have.Versions(), w.Versions()) {
			continue
		}
		if at < 0 || gap < off {
			at, off = i, gap
		}
	}
	if at < 0 {
		return "", false
	}
	return l.Files[at].Path, true
}
