package playlist

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/library"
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
func (s *Syncer) twin(of *Song, want *match.Song) (found *Song) {
	if want == nil {
		return nil
	}
	w := match.Prepare(*want)
	for i, p := range s.past.songs {
		w.ISRC = want.ISRC
		if want.Seconds > 0 && p.Seconds > 0 && math.Abs(want.Seconds-p.Seconds) > 15 {
			w.ISRC = "" // some labels give two songs one code, so the names decide
		}
		if s.past.ids[i] == of.ID || w.Score(p) < match.Accept {
			continue
		}
		for _, l := range s.State.Lists {
			for _, x := range l.Songs {
				switch {
				case x.ID != s.past.ids[i] || of.refused(x.Path):
				case x.State == Here && s.Library.Has(x.Path):
					return x
				case x.State == Got && s.waiting(x.Path):
					found = x
				case found == nil && !x.Want: // a person still waits for that one
					found = &Song{State: Gone}
				}
			}
		}
	}
	return found
}

// refused says whether a person said that the file is another song. That is for
// guesses only: if the names or the id of a file fit, it is another file by now.
func (x *Song) refused(path string) bool { return path != "" && path == x.Wrong }

// replaced forgets the refused file once the right one has its place.
func (x *Song) replaced() {
	if x.refused(x.Path) {
		x.Wrong = ""
	}
}

// share gives x the file of the same song under another id. If that file is in
// doubt, it is for x too. Songs of dropped links were maybe never compared.
func (s *Syncer) share(x, twin *Song) {
	s.compare(twin)
	s.here(x, twin.Path)
	x.Rules, x.Strange = twin.Rules, twin.Strange && x.Agreed != x.Path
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
		s.compare(x)
		return
	}
	x.Strange = false // that was about a file that is gone
	want := x.names()
	path, ok := s.Library.Upload(x.ID)
	if !ok && want != nil {
		if path, ok = s.Library.Find(*want); !ok {
			// The file may have moved since MusicBrainz told which one it is.
			path, ok = s.byRecording(s.Library, x, want)
			if !ok && x.State == Here && x.Known != nil {
				// The file is gone, or MusicBrainz made two recordings one since.
				x.Known.Open = true
			}
			if !ok && !(x.State == Here && s.asks(x)) { // what MusicBrainz says is surer than the place
				path, ok = s.onAlbum(x)
			}
		}
	}
	waits := x.State == Got && s.waiting(x.Path)
	var twin *Song
	if !ok && !waits {
		twin = s.twin(x, want)
		if twin != nil && twin.State == Here {
			s.share(x, twin)
			return
		}
		if x.State != Got && s.State.Fetched[x.ID] {
			twin = nil // it had its own file, which is gone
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
	case twin != nil || x.State == Gone || s.State.Fetched[x.ID] || s.removed(x.ID, want):
		x.gone()
	case x.State == Got: // it shared the download of another song, and that is settled
		x.State, x.Path = "", ""
	}
}

// compare looks once more at a song and its file when the rules have changed
// since they were put together. Without an answer it asks the next time. A person decides what becomes of a pair that no
// longer fits, as a wrong guess would download songs that are there.
func (s *Syncer) compare(x *Song) {
	if x.Rules == match.Rules {
		return
	}
	s.unsure = false
	if fits := s.fits(x); fits || !s.unsure {
		x.Rules, x.Strange = match.Rules, !fits
	}
}

func (s *Syncer) fits(x *Song) bool {
	want := x.names()
	if want == nil || s.proven(x, want) {
		return true
	}
	// It may share the file of the same song under another id, maybe in another
	// spelling, as MusicBrainz said.
	its := func(y *Song) bool { return y.State == Here && y.Path == x.Path && s.proven(y, y.names()) }
	if twin := s.twin(x, want); twin != nil && its(twin) {
		return true
	}
	if x.Known == nil {
		return false
	}
	is := s.alike(x, want, x.Known.ID)
	for _, l := range s.State.Lists {
		for _, y := range l.Songs {
			if y.Path == x.Path && is(y) && its(y) {
				return true
			}
		}
	}
	return false
}

// proven says whether the song fits its file without the help of other ids.
func (s *Syncer) proven(x *Song, want *match.Song) bool {
	if !x.Filed.IsZero() || x.Named || x.Agreed == x.Path || s.Library.Fits(x.Path, *want) {
		return true
	}
	if path, ok := s.Library.Upload(x.ID); ok && path == x.Path {
		return true
	}
	if path, ok := s.byRecording(s.Library, x, want); ok && path == x.Path {
		return true
	}
	path, ok := s.onAlbum(x)
	return ok && path == x.Path
}

// follow finds the files of dropped playlists that were moved or replaced since,
// as their songs are not looked at otherwise. It asks no website.
func (s *Syncer) follow() {
	for _, l := range s.State.Lists {
		if !l.Off || l.Kind != "playlist" {
			continue
		}
		for _, x := range l.Songs {
			if x.State != Here || s.Library.Has(x.Path) {
				continue
			}
			path, ok := s.Library.Upload(x.ID)
			if want := x.names(); !ok && want != nil {
				if path, ok = s.Library.Find(*want); !ok && x.Known != nil {
					path, _, ok = s.Library.Recorded(*want, x.Known.ID, x.Known.Sure)
					ok = ok && !x.refused(path)
				}
			}
			if ok {
				x.Path, x.Strange = path, false
			}
		}
	}
}

// gone notes that a person removed the song. Nobody waits for it any more.
func (x *Song) gone() { x.State, x.Path, x.Soon = Gone, "", false }

// asks says whether MusicBrainz has still to be asked about a file that is gone.
func (s *Syncer) asks(x *Song) bool {
	return s.Recording != nil && !s.away && x.Known != nil && x.Known.Open
}

// lost says whether the song counts as removed and MusicBrainz may know better.
func (s *Syncer) lost(x *Song) bool { return x.State == Gone && s.asks(x) }

// lookFor asks MusicBrainz about a song that seems to be removed. If it does not
// answer, the next run asks again.
func (s *Syncer) lookFor(x *Song) {
	want := x.names()
	if want == nil {
		x.Known.Open = false
		return
	}
	r, err := s.ask(x, *want)
	if err != nil {
		return
	}
	x.Known.Open = false
	if r.ID == "" {
		return
	}
	s.know(x, want, r)
	if path, ok := s.byRecording(s.Library, x, want); ok {
		s.here(x, path)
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
	path, ok := s.Library.OnAlbum(x.Album, cmp.Or(x.AlbumArtist, x.Artists[0]), x.Disc, placed(x.Track.Track), beside, func() []match.Placed {
		if s.Album == nil {
			return nil
		}
		all, err := s.Album(x.Track.Track)
		if err != nil { // the song counts as not found, as with any unknown name
			s.unsure = true
		}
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
	return path, ok && !x.refused(path)
}

func placed(t spotify.Track) match.Placed {
	return match.Placed{Song: match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds, ISRC: t.ISRC}, Place: t.Number}
}

// recorded is the last look before a download: the library may have the
// recording under names and a code Spotify does not know. Without an answer the
// song counts as missing, as MusicBrainz knows far from all songs, unless it was
// known before.
func (s *Syncer) recorded(x *Song) bool {
	want := x.names()
	if s.Recording == nil || x.Link != "" || x.Pick != "" || want == nil {
		return false
	}
	r, err := s.ask(x, *want)
	if err != nil && x.Known != nil {
		return s.same(x, want, x.Known.ID)
	}
	if err != nil || r.ID == "" {
		return false
	}
	x.Recording = r.ID // for the tags of the download
	s.know(x, want, r)
	if path, ok := s.byRecording(s.Library, x, want); ok {
		s.Say("the library has %s as %s", x.name(), path)
		s.here(x, path)
		return true
	}
	if s.Removed != nil && !x.Want {
		if _, ok := s.byRecording(s.Removed, x, want); ok {
			x.gone()
			return true
		}
	}
	return s.same(x, want, r.ID)
}

// alike tells which songs are this recording under another id. A code can be
// wrong, so the version and the length must fit too.
func (s *Syncer) alike(x *Song, want *match.Song, recording string) func(*Song) bool {
	made := match.Prepare(*want)
	return func(y *Song) bool {
		if recording == "" || y.ID == x.ID || !s.State.Fetched[y.ID] || y.Recording != recording && (y.Known == nil || y.Known.ID != recording) {
			return false
		}
		n := y.names()
		if n == nil || math.Abs(n.Seconds-want.Seconds) > brainz.Close {
			return false
		}
		p := match.Prepare(*n)
		return slices.Equal(p.Versions(), made.Versions())
	}
}

// same looks for the recording among the songs that were fetched before under
// another id and in another spelling, and says whether there is one.
func (s *Syncer) same(x *Song, want *match.Song, recording string) bool {
	is := s.alike(x, want, recording)
	var got, gone bool
	path := ""
	for _, l := range s.State.Lists {
		for _, y := range l.Songs {
			if !is(y) {
				continue
			}
			if y.State == Got && !s.waiting(y.Path) || y.State == Here && !s.Library.Has(y.Path) {
				// Its turn comes later in this run, or never if its link was dropped.
				if s.look(y); s.lost(y) {
					s.lookFor(y)
				}
			}
			switch {
			case x.refused(y.Path):
			case y.State == Here && s.Library.Has(y.Path):
				s.share(x, y)
				return true
			case y.State == Got && s.waiting(y.Path):
				got, path = true, y.Path
			case y.State == Gone:
				gone = true
			}
		}
	}
	switch {
	case got: // one download will do for both
		x.State, x.Path = Got, path
		x.Want, x.Soon = false, false
	case gone && !x.Want:
		x.gone()
	default:
		return false
	}
	return true
}

// know keeps what MusicBrainz said about the song's own code.
func (s *Syncer) know(x *Song, want *match.Song, r brainz.Recording) {
	own := match.Prepare(*want)
	r.Codes = slices.Clone(r.Codes)
	x.Known = &Known{Recording: r, Sure: []string{own.Code(r.Codes)}}
}

// byRecording finds the file of a song that MusicBrainz knows. A code may belong
// to another recording too, so MusicBrainz has to confirm the one that leads to
// a file. If it does not, another file may still be the right one.
func (s *Syncer) byRecording(l *library.Library, x *Song, want *match.Song) (string, bool) {
	k := x.Known
	if k == nil {
		return "", false
	}
	codes := slices.Clone(k.Codes)
	for {
		path, code, ok := l.Recorded(*want, k.ID, codes)
		if ok && l == s.Library && x.refused(path) {
			return "", false
		}
		if !ok || code == "" || slices.Contains(k.Sure, code) {
			return path, ok
		}
		r, err := s.ask(x, match.Song{ISRC: code, Seconds: want.Seconds})
		if err == nil && r.ID == k.ID {
			k.Sure = append(k.Sure, code)
			return path, true
		}
		isIt := func(c string) bool { return c == code }
		if err == nil {
			k.Codes = slices.DeleteFunc(k.Codes, isIt)
		}
		codes = slices.DeleteFunc(codes, isIt)
	}
}

// ask asks MusicBrainz and says once in a run that it does not answer.
func (s *Syncer) ask(x *Song, about match.Song) (brainz.Recording, error) {
	if s.Recording == nil {
		return brainz.Recording{}, brainz.ErrAway
	}
	r, err := s.Recording(about)
	s.unsure = s.unsure || err != nil
	if err != nil && !errors.Is(err, context.Canceled) && !s.away {
		s.away = errors.Is(err, brainz.ErrAway)
		s.Say("%s: %v", x.name(), err)
	}
	return r, err
}

// here notes where in the library the song is.
func (s *Syncer) here(x *Song, path string) {
	s.spare(x)
	if x.State != Here || x.Path != path { // the path of a download is one in the inbox
		x.Filed = time.Time{} // this file came from elsewhere
	}
	x.State, x.Path, x.Error, x.Offer, x.Next = Here, path, "", nil, time.Time{}
	x.Want, x.Soon, x.Pick = false, false, ""
	x.Rules, x.Strange = match.Rules, false
	x.replaced()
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
	twin := s.twin(x, want)
	if twin != nil && twin.State == Here {
		if s.compare(twin); twin.Strange || twin.Rules != match.Rules {
			return // the download is surer than a file in doubt, or one nobody could compare
		}
	}
	switch {
	case twin != nil && twin.State == Here:
		s.share(x, twin)
	case asked:
	case twin != nil && twin.State == Got:
		s.spare(x)
		x.Path = twin.Path
	case twin != nil || s.removed("", want):
		s.spare(x)
		x.gone()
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
	x.Strange = false
	x.replaced()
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
