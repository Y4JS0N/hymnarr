package match

import (
	"math"
	"slices"
)

// Placed is a song with its number on one disc of an album, or 0 if it is on
// another disc than the wanted one.
type Placed struct {
	Song
	Place int
}

// InPlace compares two track lists of one album and returns which of have is
// the wanted song, or -1. It is for a song whose title is written in a way no
// rule knows: when the other songs are all where they should be, the one in
// this song's place with its length is this song. Songs of beside may be
// missing from have, as a library need not hold the whole album. Whole returns
// all other songs of the album, or nothing, and may be nil. It is asked only when
// no name fits and the place has to decide, as another edition may have a song
// there that beside lacks. With sorted set, have is known to be of one disc.
func InPlace(want Placed, beside []Placed, have []Prepared, places []int, sorted bool, whole func() []Placed) int {
	i, named := inPlace(want, beside, have, places, false)
	if i < 0 || named {
		return i
	}
	if whole == nil {
		return -1
	}
	var disc, others []Placed
	for _, p := range whole() {
		if p.Place > 0 {
			disc = append(disc, p)
		} else {
			others = append(others, p)
		}
	}
	i, _ = inPlace(want, disc, have, places, true)
	// Files without disc numbers may be of any disc.
	if i >= 0 && slices.ContainsFunc(others, func(p Placed) bool {
		w := Prepare(p.Song)
		return w.score(&have[i]) >= Accept || !sorted && rival(want, p, have[i]) && !slices.ContainsFunc(have, func(h Prepared) bool { return w.score(&h) >= Accept })
	}) {
		return -1
	}
	return i
}

// rival says whether the length allows that have is the song p and not the wanted
// one. Lengths may be cut to whole seconds, so p must be off by a second more
// than the wanted song to be ruled out. One that is not known allows it.
func rival(want, p Placed, have Prepared) bool {
	if p.Seconds <= 0 || have.Seconds <= 0 {
		return true
	}
	off := math.Abs(p.Seconds - have.Seconds)
	return off <= 3 && off <= math.Abs(want.Seconds-have.Seconds)+1
}

// inPlace also says whether it is the name that fits. With full set, beside
// is the whole disc, of which have may hold a small part.
func inPlace(want Placed, beside []Placed, have []Prepared, places []int, full bool) (i int, named bool) {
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
	against, apart := 0, 0.0 // apart is how far the lengths of the others are off
	for k, b := range beside {
		if at[k] >= 0 {
			if places[at[k]]-b.Place != shift {
				against++
			} else {
				apart = max(apart, math.Abs(b.Seconds-have[at[k]].Seconds))
			}
			continue
		}
		// Where one title is translated others are too, so a song of the same
		// length in the place of this one does not speak against the album.
		i := slices.Index(places, b.Place+shift)
		if i >= 0 && (taken[i] || !(b.Seconds > 0 && math.Abs(b.Seconds-have[i].Seconds) <= 2)) {
			against++
		}
	}
	if agree < 3 || agree < 4*against || !full && agree*2 < len(beside) {
		return -1, false
	}
	// The album may have another order there. A song with the wanted name is the
	// song, and if its length is wrong, the one in its place still is not.
	w, best := Prepare(want.Song), 0.0
	i = -1
	for j := range have {
		if s := w.score(&have[j]); !taken[j] && s >= Accept && s > best {
			i, best = j, s
		}
	}
	if i >= 0 {
		return i, true
	}
	// Files of two discs without disc numbers have each number twice, and the
	// one in this place may be of the other disc.
	once := slices.Sorted(slices.Values(places))
	i = slices.Index(places, want.Place+shift)
	if i < 0 || len(slices.Compact(once)) < len(places) || taken[i] || want.Seconds <= 0 || math.Abs(want.Seconds-have[i].Seconds) > 2 {
		return -1, false
	}
	// Another song that was not found by name may have changed places with this one.
	for k, b := range beside {
		if at[k] < 0 && rival(want, b, have[i]) {
			return -1, false
		}
	}
	alike, ok := w.SameVersion(have[i])
	for j := range have {
		if other, _ := w.SameVersion(have[j]); j != i && other >= 0.85 && other > alike {
			return -1, false
		}
	}
	// Two editions may have different songs in one place. A name with nothing in
	// common, as in another alphabet, needs most of the album to agree and a length
	// that fits as well as those of the others do. In one edition they are off by
	// some hundredths of a second. Of lengths in whole seconds each is off by chance.
	// Two codes that differ speak against any name.
	if apart += 0.25; apart > 1 || !slices.ContainsFunc(have, func(h Prepared) bool { return h.Seconds != math.Trunc(h.Seconds) }) {
		apart = 1
	}
	codes := len(w.codes) > 0 && len(have[i].codes) > 0
	if !ok || codes || alike < 0.5 && (against > 0 || agree*2 < len(have) || math.Abs(want.Seconds-have[i].Seconds) > apart) {
		return -1, false
	}
	return i, false // "Falling" and "Calling" may be two songs of one album
}
