// Package playlist keeps the library in step with playlists, albums and songs
// elsewhere. It only ever adds: a song taken off a playlist stays in the
// library and in the playlist here.
package playlist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Y4JS0N/holyarrs-music-links/internal/fetch"
	"github.com/Y4JS0N/holyarrs-music-links/internal/library"
	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
	"github.com/Y4JS0N/holyarrs-music-links/internal/shelf"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
)

// What became of a song.
const (
	Here    = "here"    // in the library, Path says where
	Got     = "got"     // downloaded, waiting to be filed; Path is in the inbox
	NoMatch = "nomatch" // no upload is surely this song
	Failed  = "failed"  // to be tried again
	Gone    = "gone"    // someone removed it, so it is not fetched again
)

// Song is one entry of a source.
type Song struct {
	upload.Track
	State string    `json:"state"`
	Path  string    `json:"path,omitempty"`
	Error string    `json:"error,omitempty"`
	Near  string    `json:"near,omitempty"` // the best doubtful upload
	Tries int       `json:"tries,omitempty"`
	Next  time.Time `json:"next,omitzero"`  // not tried again before this
	Left  bool      `json:"left,omitempty"` // no longer on the playlist
}

// List is a source and all songs it ever held, in the source's order.
type List struct {
	Source
	Title string    `json:"title"`
	Kind  string    `json:"kind"`
	Read  time.Time `json:"read,omitzero"`
	Error string    `json:"error,omitempty"`
	Songs []*Song   `json:"songs"`
}

// State is what is remembered between runs. Fetched holds the id of every
// song that was ever downloaded.
type State struct {
	Lists   []*List         `json:"lists"`
	Fetched map[string]bool `json:"fetched"`
}

func Load(path string) (*State, error) {
	s := &State{Fetched: map[string]bool{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", path, err)
	}
	if s.Fetched == nil {
		s.Fetched = map[string]bool{}
	}
	return s, nil
}

// Remote reads links and downloads songs.
type Remote interface {
	Read(ctx context.Context, link string) (title, kind string, songs []upload.Track, err error)
	// Get downloads one song and returns it as it was filed, for an upload
	// says more about itself than a playlist does.
	Get(ctx context.Context, t upload.Track) (upload.Track, fetch.Report, error)
}

// Syncer brings a State up to date.
type Syncer struct {
	State   *State
	Library *library.Library
	Removed *library.Library // songs someone threw out; may be nil
	Remote  Remote
	Save    func() error
	Now     func() time.Time
	Say     func(format string, args ...any)
	Dry     bool // decide everything, download nothing
	Limit   int  // the most downloads in one run; 0 means no limit
	Inbox   string
	Shelf   *shelf.Shelf // files downloads in the library; without it they stay in the inbox
}

// Counts sums up a run.
type Counts struct {
	Songs, Here, Got, NoMatch, Failed, Gone, Waiting int
	Unread                                           int // sources that could not be read
}

// ErrBlocked ends a run in which nothing downloads any more. The songs keep
// their turn.
var ErrBlocked = errors.New("several downloads in a row failed, so the site is probably refusing them")

const inARow = 5

// Albums and songs hardly ever change, so they are read again only this often.
const settled = 30 * 24 * time.Hour

// Run reads every source, finds what is already in the library and downloads
// the rest.
func (s *Syncer) Run(ctx context.Context, sources []Source) (Counts, error) {
	var c Counts
	refused := false
	for _, src := range sources {
		if ctx.Err() != nil {
			return c, ctx.Err()
		}
		l := s.list(src)
		if l.Kind != "" && l.Kind != "playlist" && s.Now().Sub(l.Read) < settled {
			continue
		}
		if id := upload.Single(src.Link); id != "" {
			if s.known(id) {
				l.Error, l.Kind, l.Read = "", "track", s.Now()
				if len(l.Songs) == 0 {
					l.Songs = []*Song{{Track: upload.Track{Track: spotify.Track{ID: id}, Link: src.Link}}}
				}
				continue
			}
			if refused {
				l.Error = upload.ErrRefused.Error()
				c.Unread++
				continue
			}
		}
		title, kind, songs, err := s.Remote.Read(ctx, src.Link)
		if err != nil {
			l.Error = err.Error()
			c.Unread++
			refused = refused || errors.Is(err, upload.ErrRefused)
			s.Say("%s: %v", l.name(), err)
		} else {
			l.Error, l.Title, l.Kind, l.Read = "", title, kind, s.Now()
			l.merge(songs)
		}
	}
	if err := s.Save(); err != nil {
		return c, err
	}
	err := s.fill(ctx, sources, &c)
	return c, errors.Join(err, s.Save())
}

func (s *Syncer) list(src Source) *List {
	for _, l := range s.State.Lists {
		if l.Link == src.Link {
			l.Name = src.Name
			return l
		}
	}
	l := &List{Source: src}
	s.State.Lists = append(s.State.Lists, l)
	return l
}

func (l *List) name() string {
	for _, n := range []string{l.Name, l.Title} {
		if n != "" {
			return n
		}
	}
	return l.Link
}

// merge takes over the source's order. Songs it no longer holds stay, at the end.
func (l *List) merge(songs []upload.Track) {
	old := map[string]*Song{}
	for _, x := range l.Songs {
		old[x.ID] = x
	}
	var out []*Song
	seen := map[string]bool{}
	for _, t := range songs {
		if seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		x := old[t.ID]
		if x == nil {
			x = &Song{Track: t}
		} else if x.State != Here && x.State != Got {
			x.Track = t
		}
		x.Left = false
		out = append(out, x)
	}
	for _, x := range l.Songs {
		if !seen[x.ID] {
			x.Left = true
			out = append(out, x)
		}
	}
	l.Songs = out
}

func (s *Syncer) fill(ctx context.Context, sources []Source, c *Counts) error {
	done := map[string]*Song{} // the same song on two playlists is one song
	bad, tries := 0, 0
	var stop error // set once nothing more is to be downloaded; the rest is still looked up
	for _, src := range sources {
		for _, x := range s.list(src).Songs {
			c.Songs++
			if first := done[x.ID]; first != nil {
				x.State, x.Path, x.Error, x.Near, x.Tries, x.Next = first.State, first.Path, first.Error, first.Near, first.Tries, first.Next
				c.count(x)
				continue
			}
			s.look(x)
			if x.State == Got { // left over from a run that could not file it
				s.file(x)
			}
			if x.State == Failed && x.Tries == 0 {
				x.State = "" // YouTube refused the last run, which says nothing about the song
			}
			if x.Left && x.State == "" { // another playlist may still want it
				c.count(x)
				continue
			}
			done[x.ID] = x
			due := !x.Left && (x.State == "" || (x.State == Failed || x.State == NoMatch) && !s.Now().Before(x.Next))
			if !due || stop != nil || s.Dry || s.Limit > 0 && tries >= s.Limit {
				c.count(x)
				continue
			}
			tries++
			err := s.get(ctx, x)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil {
				s.Say("got %s", x.Path)
				s.file(x)
			}
			c.count(x)
			switch {
			case err == nil:
				bad = 0
			case x.State == NoMatch:
				s.Say("no match for %s - %s", strings.Join(x.Artists, ", "), x.Title)
			default:
				bad++
				s.Say("failed %s - %s: %v", strings.Join(x.Artists, ", "), x.Title, err)
			}
			if saved := s.Save(); saved != nil {
				return saved
			}
			if errors.Is(err, upload.ErrRefused) {
				stop = err
			} else if bad == inARow {
				stop = ErrBlocked
			}
		}
	}
	return stop
}

func (c *Counts) count(x *Song) {
	switch x.State {
	case Here:
		c.Here++
	case Got:
		c.Got++
	case NoMatch:
		c.NoMatch++
	case Failed:
		c.Failed++
	case Gone:
		c.Gone++
	default:
		c.Waiting++
	}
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
	var want *match.Song
	path, ok := s.Library.Upload(x.ID)
	if x.Link == "" || x.Sure { // a doubtful name could find the wrong song
		want = &match.Song{Title: x.Title, Artists: x.Artists, Seconds: x.Seconds, ISRC: x.ISRC}
	}
	if !ok && want != nil {
		path, ok = s.Library.Find(*want)
	}
	switch {
	case ok:
		if x.State == Got && s.Shelf != nil && !s.Dry && s.waiting(x.Path) {
			if err := s.Shelf.SetAside(x.Path); err != nil {
				s.Say("%s is not needed, but stays in the inbox: %v", x.Path, err)
			}
		}
		x.State, x.Path, x.Error, x.Near, x.Next = Here, path, "", "", time.Time{}
		s.State.Fetched[x.ID] = true
	case x.State == Got && s.waiting(x.Path):
	case s.State.Fetched[x.ID] || s.removed(x.ID, want):
		x.State, x.Path = Gone, ""
	}
}

// file moves a download to its place in the library. What cannot be filed now
// stays in the inbox until the next run.
func (s *Syncer) file(x *Song) {
	if s.Shelf == nil || s.Dry {
		return
	}
	path, err := s.Shelf.Put(x.Path, x.Track, s.Library)
	if err != nil {
		x.Error = err.Error()
		s.Say("%s stays in the inbox: %v", x.Path, err)
		return
	}
	x.State, x.Path, x.Error = Here, path, ""
	s.Say("filed %s", path)
}

func (s *Syncer) waiting(path string) bool {
	_, err := os.Stat(filepath.Join(s.Inbox, path))
	return err == nil
}

func (s *Syncer) get(ctx context.Context, x *Song) error {
	t, r, err := s.Remote.Get(ctx, x.Track)
	x.Tries++
	switch {
	case err == nil:
		t.ID = x.ID
		x.Track, x.State, x.Path, x.Error, x.Near, x.Next = t, Got, filepath.Base(r.Path), "", "", time.Time{}
		s.State.Fetched[x.ID] = true
		return nil
	case errors.Is(err, fetch.ErrNoMatch):
		// Someone may upload it later.
		x.State, x.Next = NoMatch, s.Now().Add(7*24*time.Hour)
		if r.Source.ID != "" {
			x.Near = "https://music.youtube.com/watch?v=" + r.Source.ID
		}
	case errors.Is(err, upload.ErrRefused):
		x.Tries--
		x.State = Failed // not this song's fault: its turn comes in the next run
	default:
		// 6 hours, 12, 24, and so on up to 8 days.
		x.State, x.Next = Failed, s.Now().Add(6*time.Hour<<min(x.Tries-1, 5))
	}
	x.Error = err.Error()
	return err
}

// M3U is the playlist as players read it, with paths relative to its own
// folder. Songs that are not in the library are left out.
func (l *List) M3U(lib *library.Library, up string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, x := range l.Songs {
		if x.State == Here && lib.Has(x.Path) {
			fmt.Fprintf(&b, "#EXTINF:%.0f,%s - %s\n%s\n", x.Seconds, oneLine(strings.Join(x.Artists, ", ")), oneLine(x.Title), up+"/"+x.Path)
		}
	}
	return b.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Write saves the playlists, one file each. Albums and single songs are none.
func (s *Syncer) Write(dir, up string) error {
	taken := map[string]bool{}
	for _, l := range s.State.Lists {
		if l.Kind != "playlist" || len(l.Songs) == 0 {
			continue
		}
		name := fetch.FileName(l.name())
		for i := 2; taken[strings.ToLower(name)]; i++ {
			name = fetch.FileName(fmt.Sprintf("%s (%d)", l.name(), i))
		}
		taken[strings.ToLower(name)] = true
		path, text := filepath.Join(dir, name+".m3u"), l.M3U(s.Library, up)
		if old, err := os.ReadFile(path); err == nil && string(old) == text {
			continue
		}
		if err := library.Replace(path, []byte(text)); err != nil {
			return err
		}
	}
	return nil
}
