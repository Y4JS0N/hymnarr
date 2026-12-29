package match

import (
	"math"
	"slices"
)

// Placed is a song with its number on one disc of an album.
type Placed struct {
	Song
	Place int
}

// InPlace compares two track lists of one album and returns which of have is
// the wanted song, or -1. It is for a song whose title is written in a way no
// rule knows: when the other songs are all where they should be, the one in
// this song's place with its length is this song. Songs of beside may be
// missing from have, as a library need not hold the whole album.
func InPlace(want Placed, beside []Placed, have []Prepared, places []int) int {
	// On a second disc, or behind a bonus song, all numbers are off by the same.
	shifts, at := map[int]int{}, make([]int, len(beside))
	taken := map[int]bool{}
	for k, b := range beside {
		w, best := Prepare(b.Song), 0.0
		at[k] = -1
		for i := range have {
			if s := w.score(&have[i]); s >= Accept && s > best && math.Abs(b.Seconds-have[i].Seconds) <= 3 {
				at[k], best = i, s
			}
		}
		if at[k] >= 0 {
			shifts[places[at[k]]-b.Place]++
			taken[at[k]] = true
		}
	}
	shift, agree := 0, 0
	for by, n := range shifts {
		if n > agree {
			shift, agree = by, n
		}
	}
	against := 0
	for k, b := range beside {
		if at[k] >= 0 && places[at[k]]-b.Place != shift || at[k] < 0 && slices.Contains(places, b.Place+shift) {
			against++
		}
	}
	if agree < 3 || agree < 4*against || agree*2 < len(beside) {
		return -1
	}
	// The album may have another order there. A song with the wanted name is the
	// song, and if its length is wrong, the one in its place still is not.
	w, named, best := Prepare(want.Song), -1, 0.0
	for i := range have {
		if s := w.score(&have[i]); !taken[i] && s >= Accept && s > best {
			named, best = i, s
		}
	}
	if named >= 0 {
		return named
	}
	i := slices.Index(places, want.Place+shift)
	if i < 0 || taken[i] || want.Seconds <= 0 || math.Abs(want.Seconds-have[i].Seconds) > 2 {
		return -1
	}
	alike, ok := w.SameVersion(have[i])
	for j := range have {
		if other, _ := w.SameVersion(have[j]); j != i && other >= 0.85 && other > alike {
			return -1
		}
	}
	// Two editions may have different songs in one place. A name with nothing in
	// common, as in another alphabet, needs most of the album to agree, and two
	// codes that differ speak against it.
	codes := len(w.codes) > 0 && len(have[i].codes) > 0
	if !ok || alike < 0.5 && (against > 0 || agree*2 < len(have) || codes) {
		return -1
	}
	return i
}
