package playlist

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
)

// names are what the song may be searched by, or nil: a doubtful name could
// find the wrong song.
func (x *Song) names() *match.Song {
	if x.Title == "" || x.Link != "" && !x.Sure {
		return nil
	}
	return &match.Song{Title: x.Title, Artists: x.Artists, Seconds: x.Seconds, ISRC: x.ISRC}
}

// past holds the names of all songs that were ever fetched. One recording has
// many ids, such as that of the single and that of the album. The names come
// from the lists, which keep every song, so nothing more needs to be saved.
type past struct {
	at    map[string]int
	ids   []string
	songs []match.Prepared
}

func (p *past) add(x *Song) {
	n := x.names()
	if n == nil {
		return
	}
	i, ok := p.at[x.ID]
	if !ok {
		i = len(p.ids)
		p.at[x.ID] = i
		p.ids, p.songs = append(p.ids, x.ID), append(p.songs, match.Prepared{})
	}
	p.songs[i] = match.Prepare(*n)
}

func (s *Syncer) recall() {
	s.past = past{at: map[string]int{}}
	for _, l := range s.State.Lists {
		for _, x := range l.Songs {
			if s.State.Fetched[x.ID] {
				s.past.add(x)
			}
		}
	}
}

// fetched remembers that the song was in the library or downloaded once.
func (s *Syncer) fetched(x *Song) {
	s.State.Fetched[x.ID] = true
	if s.past.at != nil { // else the next run recalls it
		s.past.add(x)
	}
}

// twin looks for a song with another id that is the same recording and was
// fetched before. It prefers one that is still there, and else returns one
// that is gone.
func (s *Syncer) twin(id string, want *match.Song) (found *Song) {
	if want == nil {
		return nil
	}
	w := match.Prepare(*want)
	for i, p := range s.past.songs {
		w.ISRC = want.ISRC
		if want.Seconds > 0 && p.Seconds > 0 && math.Abs(want.Seconds-p.Seconds) > 15 {
			w.ISRC = "" // some labels give two songs one code, so the names decide
		}
		if s.past.ids[i] == id || w.Score(p) < match.Accept {
			continue
		}
		for _, l := range s.State.Lists {
			for _, x := range l.Songs {
				switch {
				case x.ID != s.past.ids[i]:
				case x.State == Here && s.Library.Has(x.Path):
					return x
				case x.State == Got && s.waiting(x.Path):
					found = x
				case found == nil:
					found = &Song{State: Gone}
				}
			}
		}
	}
	return found
}

// known says whether a video was ever downloaded, by this or by hand.
func (s *Syncer) known(id string) bool {
	_, ok := s.Library.Upload(id)
	return ok || s.State.Fetched[id] || s.removed(id, nil)
}

func (s *Syncer) removed(id string, want *match.Song) bool {
	if s.Removed == nil {
		return false
	}
	_, ok := s.Removed.Upload(id)
	if !ok && want != nil {
		_, ok = s.Removed.Find(*want)
	}
	return ok
}

// look checks what the library says about a song, without downloading.
func (s *Syncer) look(x *Song) {
	if x.State == Here && s.Library.Has(x.Path) {
		return
	}
	want := x.names()
	path, ok := s.Library.Upload(x.ID)
	if !ok && want != nil {
		if path, ok = s.Library.Find(*want); !ok {
			// On an older edition another song may stand there. If the file says
			// which recording it is, that settles it.
			if path, ok = s.onAlbum(x); ok {
				if id := s.Library.Recording(path); id != "" {
					r := s.recording(x, want)
					ok = r.ID == "" || r.ID == id
				}
			}
		}
	}
	waits := x.State == Got && s.waiting(x.Path)
	var twin *Song
	if !ok && !waits && (x.State == Got || !s.State.Fetched[x.ID]) {
		if twin = s.twin(x.ID, want); twin != nil && twin.State == Here {
			path, ok = twin.Path, true
		}
	}
	switch {
	case ok:
		s.here(x, path)
	case waits:
	case x.Want || x.Pick != "":
		if x.State == Gone || x.State == Here {
			x.State, x.Path = "", ""
		}
	case twin != nil && twin.State == Got: // one download will do for both
		x.State, x.Path = Got, twin.Path
	case twin != nil || s.State.Fetched[x.ID] || s.removed(x.ID, want):
		x.State, x.Path = Gone, ""
	}
}

// onAlbum looks for the song by its place among the other songs of its album.
func (s *Syncer) onAlbum(x *Song) (string, bool) {
	near := func(songs []spotify.Track) (out []match.Placed) {
		for _, t := range songs {
			if max(t.Disc, 1) == max(x.Disc, 1) && t.Number != x.Number {
				out = append(out, placed(t))
			}
		}
		return out
	}
	beside := near(s.beside(x))
	if len(beside) < 3 {
		return "", false
	}
	return s.Library.OnAlbum(x.Album, cmp.Or(x.AlbumArtist, x.Artists[0]), x.Disc, placed(x.Track.Track), beside, func() []match.Placed {
		if s.Album == nil {
			return nil
		}
		all := s.Album(x.Track.Track)
		out := near(all)
		for _, t := range all {
			if max(t.Disc, 1) != max(x.Disc, 1) {
				p := placed(t)
				p.Place = 0
				out = append(out, p)
			}
		}
		return out
	})
}

func placed(t spotify.Track) match.Placed {
	return match.Placed{Song: match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds, ISRC: t.ISRC}, Place: t.Number}
}

// recorded is the last look before a download: the library may have the
// recording under names and a code Spotify does not know. Without an answer the
// song counts as missing, as MusicBrainz knows far from all songs.
func (s *Syncer) recorded(x *Song) bool {
	want := x.names()
	if x.Pick != "" || want == nil {
		return false
	}
	r := s.recording(x, want)
	if r.ID == "" {
		return false
	}
	x.Recording = r.ID // for the tags of the download
	if path, ok := s.Library.Recorded(*want, r.ID, r.Codes); ok {
		s.Say("the library has %s as %s", x.name(), path)
		s.here(x, path)
		return true
	}
	if s.Removed != nil && !x.asked() {
		if _, ok := s.Removed.Recorded(*want, r.ID, r.Codes); ok {
			x.State, x.Path = Gone, ""
			return true
		}
	}
	return false
}

// recording asks MusicBrainz about a song, once in a run.
func (s *Syncer) recording(x *Song, want *match.Song) brainz.Recording {
	if s.Recording == nil || x.Link != "" {
		return brainz.Recording{}
	}
	if r, ok := s.recordings[x.ID]; ok {
		return r
	}
	r, err := s.Recording(*want)
	if err != nil && !errors.Is(err, context.Canceled) && !s.away {
		s.away = errors.Is(err, brainz.ErrAway)
		s.Say("%s: %v", x.name(), err)
	}
	s.recordings[x.ID] = r
	return r
}

// here notes where in the library the song is.
func (s *Syncer) here(x *Song, path string) {
	s.spare(x)
	if x.Path != path {
		x.Filed = time.Time{} // this file came from elsewhere
	}
	x.State, x.Path, x.Error, x.Offer, x.Next = Here, path, "", nil, time.Time{}
	x.Want, x.Soon, x.Pick = false, false, ""
	s.fetched(x)
}

// spare puts a download aside that turned out not to be needed.
func (s *Syncer) spare(x *Song) {
	if x.State != Got || s.Shelf == nil || s.Dry || !s.waiting(x.Path) {
		return
	}
	if err := s.Shelf.SetAside(x.Path); err != nil {
		s.Say("%s is not needed, but stays in the inbox: %v", x.Path, err)
	}
}

// lookAgain is for a fresh download. Only the upload itself says for sure what
// an entry of a YouTube playlist is called, so the names were not compared
// before. asked means a person wants the song even if it was thrown out.
func (s *Syncer) lookAgain(x *Song, asked bool) {
	want := x.names()
	if x.Link == "" || want == nil {
		return
	}
	if path, ok := s.Library.Find(*want); ok {
		s.here(x, path)
		return
	}
	twin := s.twin(x.ID, want)
	switch {
	case twin != nil && twin.State == Here:
		s.here(x, twin.Path)
	case asked:
	case twin != nil && twin.State == Got:
		s.spare(x)
		x.Path = twin.Path
	case twin != nil || s.removed("", want):
		s.spare(x)
		x.State, x.Path = Gone, ""
	}
}

// file moves a download to its place in the library. What cannot be filed now
// stays in the inbox until the next run.
// It returns why the song is still in the inbox.
func (s *Syncer) file(x *Song) error {
	if s.Shelf == nil || s.Dry {
		return nil
	}
	path, err := s.Shelf.Put(x.Path, x.Track, s.Library)
	if err != nil {
		x.Error = err.Error()
		s.Say("%s stays in the inbox: %v", x.Path, err)
		return err
	}
	x.State, x.Path, x.Error, x.Filed = Here, path, "", s.Now()
	s.fetched(x)
	s.Say("filed %s", path)
	return nil
}

// waiting says whether a download is in the inbox. While the inbox itself cannot
// be read it counts as there, or it would pass for one a person removed.
func (s *Syncer) waiting(path string) bool {
	_, err := os.Stat(filepath.Join(s.Inbox, path))
	if errors.Is(err, fs.ErrNotExist) {
		_, away := os.Stat(s.Inbox)
		return away != nil
	}
	return true
}
