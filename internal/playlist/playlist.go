// Package playlist keeps the library in step with playlists, albums and songs
// elsewhere. It only ever adds: a song taken off a playlist stays in the
// library and in the playlist here.
package playlist

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/shelf"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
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
	State string          `json:"state"`
	Path  string          `json:"path,omitempty"`
	Error string          `json:"error,omitempty"`
	Offer *ytmusic.Result `json:"offer,omitempty"` // the best doubtful upload
	Not   []string        `json:"not,omitempty"`   // uploads a person turned down
	Pick  string          `json:"pick,omitempty"`  // the upload a person picked
	Want  bool            `json:"want,omitempty"`  // a person asked for it back
	Soon  bool            `json:"soon,omitempty"`  // a person waits for it, so it comes first
	Named bool            `json:"named,omitempty"` // a person checked the names
	Filed time.Time       `json:"filed,omitzero"`  // when this put it in the library
	Tries int             `json:"tries,omitempty"`
	Next  time.Time       `json:"next,omitzero"`  // not tried again before this
	Left  bool            `json:"left,omitempty"` // no longer on the playlist
	// Artist is who an upload is by, if that was looked up without downloading it.
	Artist string `json:"artist,omitempty"`
	// Known is what MusicBrainz said about it, to find its file again after a move.
	Known *Known `json:"known,omitempty"`
	// Rules are the match.Rules by which Path was last found to be this song.
	Rules int `json:"rules,omitempty"`
	// Strange is set when newer rules no longer take Path for this song, until a
	// person says what is right. Agreed is the file they said is right.
	Strange bool   `json:"strange,omitempty"`
	Agreed  string `json:"agreed,omitempty"`
	// Wrong is the file they said is another song, so it is never taken again.
	Wrong string `json:"wrong,omitempty"`
	// Beside are the other known songs of its album, for Remote.Get.
	Beside []spotify.Track `json:"-"`
}

// Known is a recording with the codes that are surely its own alone.
type Known struct {
	brainz.Recording
	Sure []string `json:"sure,omitempty"`
	// Open is set when the file is gone and MusicBrainz has not said since then
	// whether the recording has another id or code now.
	Open bool `json:"open,omitempty"`
}

// List is a source and all songs it ever held, in the source's order.
type List struct {
	Source
	Title string    `json:"title"`
	Kind  string    `json:"kind"`
	Read  time.Time `json:"read,omitzero"`
	Error string    `json:"error,omitempty"`
	Off   bool      `json:"off,omitempty"`  // no longer kept in step
	File  string    `json:"file,omitempty"` // the name its playlist file was last written under
	Songs []*Song   `json:"songs"`
	tried time.Time // when a read last failed; forgotten at a restart, which may have mended it
}

// State is what is remembered between runs. Fetched holds the id of every
// song that was ever downloaded.
type State struct {
	Lists   []*List         `json:"lists"`
	Fetched map[string]bool `json:"fetched"`
	Marked  bool            `json:"marked,omitempty"` // the playlist files have their mark, see Write
	Taken   map[string]bool `json:"taken,omitempty"`  // names of the playlist files TakeOver is done with
}

func Load(path string) (*State, error) {
	s := &State{Fetched: map[string]bool{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		s.Marked = true // nothing here was written by a version without marks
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
	Get(ctx context.Context, x *Song) (upload.Track, fetch.Report, error)
	// Look reads what an upload says about itself without downloading it.
	Look(ctx context.Context, link string) (upload.Track, error)
	// Rename changes the names in a song's tags.
	Rename(ctx context.Context, file string, t upload.Track) error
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
	Fresh   time.Duration           // a playlist read this short a time ago is not read again
	Hold    error                   // when set, nothing is downloaded, for this reason
	Between func(doing string) bool // called before each step; true ends the run early
	Shelf   *shelf.Shelf            // files downloads in the library; without it they stay in the inbox
	// TakeOver lets Write replace playlist files another program made, if they
	// are named like a list here. It does so once for each name, so that a person
	// can still take the mark out of a file and keep it.
	TakeOver bool

	// Album lists all songs of the album a song is on, or none. It may be nil.
	Album func(t spotify.Track) ([]spotify.Track, error)

	// Recording asks MusicBrainz which recording a song is. It may be nil.
	Recording func(want match.Song) (brainz.Recording, error)

	past   past
	away   bool // MusicBrainz was given up, which is said once
	unsure bool // a site did not answer while a pair was compared
}

// Counts sums up a run.
type Counts struct {
	Songs, Here, Got, NoMatch, Failed, Gone, Waiting int
	Unread                                           int // sources that could not be read
}

// ErrBlocked ends a run in which nothing downloads any more. The songs keep
// their turn.
var ErrBlocked = errors.New("several downloads in a row failed, so the site is probably refusing them")

// ErrUnfiled ends a run whose downloads pile up in the inbox.
var ErrUnfiled = errors.New("several downloads in a row could not be put in the library; the log of the helper says why")

// closed is why a song waits whose folder nobody can write to.
const closed = "the folder of this artist is locked or only a link, so its songs wait"

const inARow = 5

// ErrStopped means Between ended the run.
var ErrStopped = errors.New("the run was ended early")

func (s *Syncer) between(doing string) bool { return s.Between != nil && s.Between(doing) }

// rests says how long a list of this kind is not read again. Albums and songs
// hardly ever change. An artist does, but reading all their songs takes a good
// part of what Spotify allows in a day.
func rests(kind string) time.Duration {
	switch kind {
	case "", "playlist":
		return 0
	case "artist":
		return 7 * 24 * time.Hour
	}
	return 30 * 24 * time.Hour
}

// old says whether a version that did not keep the ids of albums read the list,
// and a song that still waits may need its album. Such a list is read before its
// rest is over, but only about once a day while that fails.
func (l *List) old() bool {
	return slices.ContainsFunc(l.Songs, func(x *Song) bool {
		return x.Link == "" && x.Album != "" && x.AlbumID == "" && !x.Left && !x.Named && (x.State == "" || x.State == Failed || x.State == NoMatch)
	})
}

// justTried says whether a read failed less than about a day ago. It
// leaves room for a daily sync that starts a little earlier than the last.
func (s *Syncer) justTried(l *List) bool {
	since := s.Now().Sub(l.tried)
	return since >= 0 && since < 20*time.Hour
}

// TryAgain has lists whose read just failed read by the next run.
func (s *Syncer) TryAgain() {
	for _, l := range s.State.Lists {
		l.tried = time.Time{}
	}
}

// Run reads every source, finds what is already in the library and downloads
// the rest.
func (s *Syncer) Run(ctx context.Context, sources []Source) (Counts, error) {
	var c Counts
	if !s.Dry && s.Inbox != "" {
		fetch.Clean(s.Inbox)
	}
	refused := errors.Is(s.Hold, upload.ErrRefused)
	for _, src := range sources {
		if ctx.Err() != nil {
			return c, ctx.Err()
		}
		l := s.list(src)
		if s.between("read " + l.name()) {
			return c, ErrStopped
		}
		if l.Off { // dropped a moment ago
			continue
		}
		if rests(l.Kind) > 0 && s.justTried(l) {
			continue
		}
		// Below zero the clock was set back since, and nothing would be read
		// until it caught up.
		if age := s.Now().Sub(l.Read); l.Error == "" && age >= 0 && (age < rests(l.Kind) && !l.old() || !l.Read.IsZero() && age < s.Fresh) {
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
		}
		if refused && onYouTube(src.Link) {
			l.Error = upload.ErrRefused.Error()
			c.Unread++
			continue
		}
		title, kind, songs, err := s.Remote.Read(ctx, src.Link)
		part := errors.Is(err, upload.ErrPart)
		if err != nil {
			if ctx.Err() != nil { // stopped from outside, which is not the link's fault
				return c, ctx.Err()
			}
			if l.Error = err.Error(); errors.Is(err, upload.ErrSite) || errors.Is(err, upload.ErrRefused) && !onYouTube(src.Link) {
				l.Error = upload.ErrSite.Error()
			}
			l.tried = s.Now()
			c.Unread++
			refused = refused || errors.Is(err, upload.ErrRefused) && onYouTube(src.Link)
			s.Say("%s: %v", l.name(), err)
		} else {
			l.Error, l.Read, l.tried = "", s.Now(), time.Time{}
		}
		if err == nil || part {
			l.Title, l.Kind = title, kind
			l.merge(songs, part)
		}
	}
	if err := s.Save(); err != nil {
		return c, err
	}
	stop := s.Hold
	if refused {
		stop = upload.ErrRefused
	}
	s.follow()
	err := s.fill(ctx, sources, &c, stop)
	return c, errors.Join(err, s.Save())
}

const youTube = "youtube.com"

// locked are the errors of songs a site sells, has lost or keeps from a country. They say nothing
// about whether it still answers. From YouTube only the ones about a country count, as it gives
// the others when it refuses too.
var (
	locked  = regexp.MustCompile(`DRM protected|Requested format is not available|HTTP Error 404|` + country.String())
	country = regexp.MustCompile(`geo restriction|from your location|in your country`)
)

func isLocked(site string, err error) bool {
	if site == youTube {
		return country.MatchString(err.Error())
	}
	return locked.MatchString(err.Error())
}

// site is where the song is loaded from. What has no link is looked for on YouTube.
func (x *Song) site() string {
	switch {
	case x.Link == "" || onYouTube(x.Link) || x.Pick != "":
		return youTube
	case strings.HasPrefix(x.Link, "https://api-v2.soundcloud.com/"):
		return "soundcloud.com"
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(x.Link, "https://"), "/")
	return host
}

// refuser is who refuses the songs of a site. On Bandcamp every artist has a
// site of their own: one can be broken alone, but a refusal is for all.
func refuser(site string) string {
	if strings.HasSuffix(site, ".bandcamp.com") {
		return "bandcamp.com"
	}
	return site
}

func onYouTube(link string) bool { return strings.HasPrefix(link, "https://www.youtube.com/") }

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

// Join adds links to keep in step with, such as those of an older list.
// Links a person dropped stay dropped.
func (s *Syncer) Join(sources []Source) {
	for _, src := range sources {
		s.list(src)
	}
}

// merge takes over the source's order. Songs it no longer holds stay, at the
// end. With only a part of the source, nobody knows which those are.
func (l *List) merge(songs []upload.Track, part bool) {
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
		} else if x.State != Here && x.State != Got && !x.Named && !(x.State == Gone && x.Sure) {
			// The names of a song that was fetched once are kept, see past.
			x.Track = t
		}
		x.Left = false
		out = append(out, x)
	}
	for _, x := range l.Songs {
		if !seen[x.ID] {
			x.Left = x.Left || !part
			out = append(out, x)
		}
	}
	l.Songs = out
}

// fill looks every song up and downloads what is missing. With stop set it only
// looks up.
func (s *Syncer) fill(ctx context.Context, sources []Source, c *Counts, stop error) error {
	s.recall()
	s.away = false
	// A dead list of an old version never learns the albums, but others may know them.
	albums := map[string]string{}
	for _, l := range s.State.Lists {
		for _, x := range l.Songs {
			albums[x.ID] = cmp.Or(albums[x.ID], x.AlbumID)
		}
	}
	s.agree()
	done := map[string]*Song{}     // the same song on two playlists is one song
	passed := map[string][]*Song{} // those that left a playlist and come before the one that counts
	on := map[string][]*Song{}
	for _, e := range s.songs(sources) {
		if !e.list.Off && !e.Song.Left {
			on[e.Song.ID] = append(on[e.Song.ID], e.Song)
		}
	}
	// yields says that x left its playlist, and a person asked for the song on
	// one that still has it.
	yields := func(x *Song) bool { return x.Left && !x.asked() && slices.ContainsFunc(on[x.ID], (*Song).asked) }
	share := func(x *Song) {
		for _, y := range passed[x.ID] {
			y.become(x)
		}
	}
	unfiled, tries := 0, 0
	bad := map[string]int{}                      // failures in a row by site
	stuck := map[string]int{}                    // songs by artist that could not be filed
	shut := map[*List]bool{}                     // lists with uploads for a closed folder
	others := errors.Is(stop, upload.ErrRefused) // only YouTube refuses
	open := func(x *Song) bool {
		return bad[x.site()] < inARow && bad[refuser(x.site())] < inARow && (stop == nil || others && x.site() != youTube)
	}
	// loose says whether the song's folder is not known to be closed.
	loose := func(x *Song) bool { return stuck[x.folder()] < 2 }
	file := func(x *Song, l *List) {
		if s.Shelf == nil || s.Dry || unfiled == inARow {
			return
		}
		err := s.file(x)
		if x.State != Got {
			unfiled = 0
			return
		}
		// One folder nobody can write to must not keep all other artists out.
		if stuck[x.folder()]++; stuck[x.folder()] > 1 {
			if x.Link != "" {
				shut[l] = true
			}
			return
		}
		if s.Shelf.Alone(err) {
			return
		}
		if unfiled++; unfiled == inARow {
			stop, others = ErrUnfiled, false
		}
	}
	// late says whether the wait is over. One longer than a week was reckoned
	// before the clock was set back.
	late := func(x *Song) bool { return !s.Now().Before(x.Next) || x.Next.Sub(s.Now()) > 8*24*time.Hour }
	// due brings a song up to date and says whether to download it now.
	due := func(x *Song, l *List) bool {
		s.look(x)
		if x.State == Got { // left over from a run that could not file it
			file(x, l)
		}
		if x.State == "" { // an old failure is not why it waits
			if x.Error = ""; !loose(x) {
				x.Error = closed
			}
		}
		return (!x.Left || x.asked()) && (x.State == "" || (x.State == Failed || x.State == NoMatch) && late(x)) &&
			open(x) && !s.Dry && (s.Limit <= 0 || tries < s.Limit) && loose(x)
	}
	for _, e := range s.songs(sources) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		x := e.Song
		if e.list.Off && !x.kept() {
			continue
		}
		c.Songs++
		x.AlbumID = cmp.Or(x.AlbumID, albums[x.ID])
		if first := done[x.ID]; first != nil && first.State == "" && yields(first) {
			passed[x.ID] = append(passed[x.ID], first) // it was asked for since
		} else if first != nil {
			x.become(first)
			c.count(x)
			continue
		}
		if yields(x) {
			passed[x.ID] = append(passed[x.ID], x)
			c.count(x)
			continue
		}
		now := due(x, e.list)
		if s.lost(x) {
			if s.between("look for " + x.name()) {
				return ErrStopped
			}
			// Notes were read, so a person may want it back or have dropped the link.
			if e.list.Off && !x.kept() { // another playlist may still have it
				c.count(x)
				continue
			}
			if s.lost(x) {
				s.lookFor(x)
			}
			now = due(x, e.list)
		}
		if x.Left && x.Waits() { // another playlist may still want it
			passed[x.ID] = append(passed[x.ID], x)
			c.count(x)
			continue
		}
		done[x.ID] = x
		share(x)
		if !now {
			c.count(x)
			continue
		}
		if s.between("get " + x.name()) {
			return ErrStopped
		}
		// That can take minutes, and a person may have changed their mind.
		if e.list.Off && !x.kept() {
			delete(done, x.ID) // another playlist may still want it
			c.count(x)
			continue
		}
		if !due(x, e.list) {
			c.count(x)
			continue
		}
		if s.recorded(x) {
			share(x)
			c.count(x)
			continue
		}
		tries++
		before, asked, site := *x, x.Want || x.Pick != "", x.site()
		var err error
		// The artist of an upload may show only once it is loaded. After one closed
		// folder in the list that is looked up first, to load no more songs for it.
		if shut[e.list] && x.Link != "" && x.Pick == "" && x.Artist == "" && !x.Named {
			err = s.peek(ctx, x)
		}
		wait := err == nil && !loose(x)
		if err == nil && !wait {
			err = s.get(ctx, x)
		}
		if err != nil && ctx.Err() != nil {
			*x = before // it did not fail, it was stopped
			return ctx.Err()
		}
		if wait {
			tries-- // nothing was loaded, so others get their turn
			x.State, x.Error = "", closed
			s.Say("waits: %s: %s", x.name(), closed)
		} else if err == nil {
			s.Say("got %s", x.Path)
			if s.lookAgain(x, asked); x.State == Got {
				file(x, e.list)
			} else {
				s.Say("not needed: the library has it or had it before")
			}
		}
		share(x)
		c.count(x)
		switch {
		case err == nil:
			bad[site], bad[refuser(site)] = 0, 0
		case x.State == NoMatch:
			s.Say("no match for %s", x.name())
		case isLocked(site, err):
			tries-- // a set full of them must not take the turn of all others
			s.Say("cannot be had: %s: %v", x.name(), err)
		default:
			if errors.Is(err, upload.ErrSite) {
				bad[refuser(site)]++
			} else {
				bad[site]++
			}
			s.Say("failed %s: %v", x.name(), err)
		}
		if saved := s.Save(); saved != nil {
			return saved
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		refused := errors.Is(err, upload.ErrRefused)
		if refused || errors.Is(err, upload.ErrSite) {
			tries-- // the songs of other sites get their turn
		}
		if refused && site != youTube {
			bad[refuser(site)] = inARow
		} else if refused {
			others = stop == nil
			stop = err
		}
	}
	if stop == nil {
		for _, n := range bad {
			if n >= inARow {
				return ErrBlocked
			}
		}
	}
	return stop
}

// become makes x the same as the song y on another list. Its place stays, and so
// does what only x knows of the recording. Nobody waits for it where it left if
// another list has it.
func (x *Song) become(y *Song) {
	left, known, recording := x.Left, x.Known, x.Recording
	*x = *y
	x.Recording = cmp.Or(x.Recording, recording)
	if x.Known == nil {
		x.Known = known
	}
	if x.Left = left; left && !y.Left {
		x.Want, x.Soon, x.Pick = false, false, ""
	}
}

// agree gives a song that is new on one list, or was left behind there, what is
// known of it from another list. Only that one may know which file it is.
func (s *Syncer) agree() {
	best := map[string]*Song{}
	for _, off := range []bool{false, true} { // dropped links are not kept up to date
		for _, l := range s.State.Lists {
			for _, x := range l.Songs {
				b, there := best[x.ID], x.State == Here && s.Library.Has(x.Path)
				switch {
				case l.Off != off:
				case b == nil && (!off || x.State == Here):
					best[x.ID] = x
				case b != nil && b.State != Here && there, b != nil && !off && b.fresh() && !x.fresh():
					best[x.ID] = x
				}
			}
		}
	}
	for _, l := range s.State.Lists {
		for _, x := range l.Songs {
			b := best[x.ID]
			if l.Off || b == nil || b == x || x.State == Here || x.State == Got || x.asked() {
				continue
			}
			if x.fresh() && !b.fresh() || b.State == Here && s.Library.Has(b.Path) {
				x.become(b)
			}
		}
	}
}

// fresh says that no run has looked at the song yet.
func (x *Song) fresh() bool {
	return x.State == "" && x.Tries == 0 && x.Known == nil && !x.Named && !x.asked()
}

// Waits says whether something is to be done that no run has looked at yet: a
// new link, or a song a person asked for.
func (st *State) Waits() bool {
	for _, l := range st.Lists {
		if l.Off {
			if slices.ContainsFunc(l.Songs, func(x *Song) bool { return x.Want && x.Next.IsZero() }) {
				return true
			}
			continue
		}
		if l.Read.IsZero() && l.Error == "" || slices.ContainsFunc(l.Songs, func(x *Song) bool { return x.asked() && x.Next.IsZero() }) {
			return true
		}
	}
	return false
}

// folder tells the artists' folders apart.
func (x *Song) folder() string {
	if x.Artist != "" && !x.Named {
		return x.Artist
	}
	return strings.ToLower(cmp.Or(x.AlbumArtist, strings.Join(x.Artists[:min(len(x.Artists), 1)], "")))
}

func (x *Song) name() string {
	if x.Title == "" { // its page was not opened yet
		return cmp.Or(x.Upload, x.Link)
	}
	return strings.Join(x.Artists, ", ") + " - " + x.Title
}

// asked says whether a person waits for this song.
func (x *Song) asked() bool { return x.Want || x.Soon || x.Pick != "" }

// Waits says that the song is missing and nobody asked for it.
func (x *Song) Waits() bool {
	return (x.State == "" || x.State == Failed || x.State == NoMatch) && !x.asked()
}

// kept says whether the song is still seen to when its link was dropped: a
// person asked for it back, or its download is not filed yet.
func (x *Song) kept() bool { return x.Want || x.State == Got }

type entry struct {
	*Song
	list *List
}

// songs are those of all sources, with what a person asked for first, and what
// is kept of dropped links. Before them come downloads that are not filed yet, so
// that a closed folder is known before anything more is loaded for it.
func (s *Syncer) songs(sources []Source) []entry {
	var got, first, rest []entry
	for _, src := range sources {
		l := s.list(src)
		for _, x := range l.Songs {
			if x.State == Got {
				got = append(got, entry{x, l})
			} else if x.asked() {
				first = append(first, entry{x, l})
			} else {
				rest = append(rest, entry{x, l})
			}
		}
	}
	for _, l := range s.State.Lists {
		if !l.Off || slices.ContainsFunc(sources, func(src Source) bool { return src.Link == l.Link }) {
			continue
		}
		for _, x := range l.Songs {
			if x.State == Got {
				got = append(got, entry{x, l})
			} else if x.kept() {
				first = append(first, entry{x, l})
			}
		}
	}
	return slices.Concat(got, first, rest)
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

// peek finds out who an upload is by.
func (s *Syncer) peek(ctx context.Context, x *Song) error {
	t, err := s.Remote.Look(ctx, x.Link)
	if err != nil {
		return s.failed(x, fetch.Report{}, err)
	}
	x.Artist = (&Song{Track: t}).folder()
	return nil
}

func (s *Syncer) get(ctx context.Context, x *Song) error {
	x.Beside = s.beside(x)
	t, r, err := s.Remote.Get(ctx, x)
	x.Beside = nil
	if err != nil {
		return s.failed(x, r, err)
	}
	t.ID = x.ID
	x.Track, x.State, x.Path, x.Error, x.Offer, x.Next = t, Got, filepath.Base(r.Path), "", nil, time.Time{}
	x.Want, x.Soon, x.Pick, x.Artist = false, false, "", ""
	x.Tries++
	s.fetched(x)
	return nil
}

// beside are the other songs of the same album on any list. An album that came
// out twice under one name has two dates.
func (s *Syncer) beside(x *Song) (out []spotify.Track) {
	if x.Link != "" || x.Album == "" || x.Number <= 0 || len(x.Artists) == 0 {
		return nil
	}
	seen := map[string]bool{x.ID: true}
	for _, l := range s.State.Lists {
		for _, y := range l.Songs {
			if !seen[y.ID] && y.Link == "" && y.Number > 0 && y.Album == x.Album && y.AlbumArtist == x.AlbumArtist && y.Date == x.Date {
				seen[y.ID] = true
				out = append(out, y.Track.Track)
			}
		}
	}
	return out
}

// failed notes why there is no download and when to try again.
func (s *Syncer) failed(x *Song, r fetch.Report, err error) error {
	x.Tries++
	soon := x.Soon
	x.Soon = false
	switch {
	case errors.Is(err, fetch.ErrNoMatch):
		// Someone may upload it later.
		x.State, x.Next = NoMatch, s.Now().Add(7*24*time.Hour)
		x.Offer = nil
		if r.Source.ID != "" {
			x.Offer = &r.Source.Result
		}
	case errors.Is(err, upload.ErrRefused):
		x.Tries--
		x.Soon = soon
		x.State, x.Error = "", "" // not this song's fault: its turn comes in the next run
		return err
	default:
		// 6 hours, 12, 24, and so on up to 8 days.
		x.State, x.Next = Failed, s.Now().Add(6*time.Hour<<min(x.Tries-1, 5))
	}
	x.Error = err.Error()
	return err
}
