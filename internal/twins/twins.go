// Package twins finds songs that are in the library more than once. It only
// lists them: which copy is one too many is for a person to say.
package twins

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Y4JS0N/holyarrs-music-links/internal/library"
	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
)

// Group is one song and all its files, named after the first of them.
type Group struct {
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Files   []File   `json:"files"`
}

// File is one copy. Its path tells the album. Size is 0 until the next scan
// for a song that was just filed.
type File struct {
	Path    string  `json:"path"`
	Seconds float64 `json:"seconds"`
	Size    int64   `json:"size,omitempty"`
}

// apart is how many seconds two copies of one recording may differ.
const apart = 3

// Find returns the songs with more than one file, in the order of their paths.
func Find(files []library.File) []Group {
	groups, _ := find(files)
	return groups
}

type song struct {
	library.File
	match.Prepared
	folder, number string   // where it is and its place on the album
	album          []string // versions all songs in the folder are, such as "live"
	taken          bool
}

// find also returns how many pairs it compared. Only songs of the same title
// and nearly the same length are, so a large library takes no longer per song.
func find(files []library.File) (groups []Group, compared int) {
	titles := map[string][]*song{}
	for _, f := range files {
		k := key(f.Title)
		if k == "" || f.Seconds <= 0 || len(f.Artists) == 0 {
			continue
		}
		titles[k] = append(titles[k], &song{File: f})
	}
	for _, all := range titles {
		if len(all) < 2 {
			continue
		}
		for _, s := range all {
			s.prepare()
		}
		slices.SortFunc(all, func(a, b *song) int {
			return cmp.Or(cmp.Compare(a.File.Seconds, b.File.Seconds), strings.Compare(a.Path, b.Path))
		})
		for i, a := range all {
			if a.taken {
				continue
			}
			same := []*song{a}
			// All are held against the shortest, so that lengths cannot creep up.
			for _, b := range all[i+1:] {
				if b.File.Seconds-a.File.Seconds > apart {
					break
				}
				if b.taken {
					continue
				}
				compared++
				if a.is(b) {
					b.taken = true
					same = append(same, b)
				}
			}
			if len(same) > 1 {
				groups = append(groups, group(same))
			}
		}
	}
	slices.SortFunc(groups, func(a, b Group) int { return strings.Compare(a.Files[0].Path, b.Files[0].Path) })
	return groups, compared
}

// whole are the versions an album's name gives to every song on it. An extended
// album only has more songs.
var whole = []string{"live", "acoustic", "instrumental", "sped up", "slowed", "8d"}

func (s *song) prepare() {
	dir, name := path.Split(s.Path)
	s.folder, s.number = dir, number.FindString(name)
	for _, k := range match.Kinds(path.Base(dir)) {
		if slices.Contains(whole, k) {
			s.album = append(s.album, k)
		}
	}
	// The ISRC is left out: some files carry the name of a website in its
	// place, the same for whole albums, and match would trust it blindly.
	s.Prepared = match.Prepare(match.Song{Title: s.File.Title, Artists: s.File.Artists, Seconds: s.File.Seconds})
}

// is compares both ways, since a guest may be named in only one of the files.
func (a *song) is(b *song) bool {
	if a.folder == b.folder && a.number != b.number && match.Fold(a.File.Title) != match.Fold(b.File.Title) {
		return false // the album itself lists them as two, such as one with a guest and one without
	}
	return slices.Equal(a.album, b.album) && max(a.Score(b.Prepared), b.Score(a.Prepared)) >= match.Accept
}

func group(same []*song) Group {
	slices.SortFunc(same, func(a, b *song) int { return strings.Compare(a.Path, b.Path) })
	g := Group{Title: same[0].File.Title, Artists: same[0].File.Artists}
	for _, s := range same {
		g.Files = append(g.Files, File{Path: s.Path, Seconds: s.File.Seconds, Size: s.Size})
	}
	return g
}

var (
	brackets = regexp.MustCompile(`[(\[][^)\]]*[)\]]`)
	dash     = regexp.MustCompile(`\s+[-–—|]\s+`)
	guest    = regexp.MustCompile(`(?i)(^|\s)(feat|ft|featuring)\b.*$`)
	number   = regexp.MustCompile(`^[\d-]*`)
	// telling words are noise to match, but part two recordings here: a cleaned
	// one from the explicit one, a demo from what was made of it later.
	telling = regexp.MustCompile(`(?i)\b(clean|original version)\b`)
)

// key is what the titles of two copies must have in common to the letter: all
// but guests and words like "Official Video". An instrumental or a new
// recording is often as long as the original, so any other word counts. "With"
// is no guest here: "Easy On Me (With Chris Stapleton)" was sung anew.
func key(title string) string {
	empty := func(s string) bool {
		return match.IsNoise(s) && !telling.MatchString(s) || strings.TrimSpace(guest.ReplaceAllString(s, "")) == ""
	}
	title = brackets.ReplaceAllStringFunc(title, func(m string) string {
		if empty(m[1 : len(m)-1]) {
			return " - " // ends a guest's name before it, but not the title
		}
		return " - " + m[1:len(m)-1] + " - "
	})
	var b strings.Builder
	for _, part := range dash.Split(title, -1) {
		if !empty(part) {
			b.WriteString(match.Fold(guest.ReplaceAllString(part, "")))
		}
	}
	if b.Len() == 0 {
		return match.Fold(title) // a song called "Video"
	}
	return b.String()
}
