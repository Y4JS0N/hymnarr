package work

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/genre"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/scripts"
	"github.com/Y4JS0N/hymnarr/internal/shelf"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

type files []string

func (f *files) String() string     { return strings.Join(*f, " ") }
func (f *files) Set(s string) error { *f = append(*f, s); return nil }

// folders and lists a run needs, from the command line.
type options struct {
	lists, archives, removed     files
	music, inbox, state, out, up string
	limit                        int
	dry, takeOver, filing, fresh bool
	noBrainz                     bool

	lock    *os.File        // held as long as the helper runs
	spotify *spotify.Client // kept, as it remembers what it read
}

func (o *options) flags(name string) *flag.FlagSet {
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	set.Var(&o.lists, "sources", "file with one link per line, or \"name | link\"; may be repeated")
	set.Var(&o.archives, "archive", "list of earlier downloads of spotdl or yt-dlp, which are not fetched again; may be repeated")
	set.StringVar(&o.music, "library", "/music", "the music library, only read unless -file is given")
	set.BoolVar(&o.filing, "file", false, "move downloads to their place in the library")
	set.StringVar(&o.inbox, "inbox", "/inbox", "folder for downloads")
	set.StringVar(&o.state, "state", "/state", "folder for what is remembered between runs")
	set.StringVar(&o.out, "playlists", "", "folder for the .m3u files; none are written without it")
	set.BoolVar(&o.takeOver, "take-over", false, "replace .m3u files of another program that are named like a playlist here")
	set.StringVar(&o.up, "up", "..", "way from that folder to the library")
	set.Var(&o.removed, "removed", "folder of songs someone threw out; those are never fetched again, even once it is emptied; may be repeated")
	set.BoolVar(&o.fresh, "new-library", false, "the library may be empty; without this an empty one counts as a disk that is not there")
	set.IntVar(&o.limit, "limit", 0, "the most downloads in one run; 0 means no limit")
	set.BoolVar(&o.noBrainz, "no-musicbrainz", false, "do not ask MusicBrainz whether the library has a missing song under another name")
	set.BoolVar(&o.dry, "dry", false, "download nothing, only say what would happen")
	return set
}

func say(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }

// syncer is ready for a run once scan has read the library.
func (o *options) syncer() (_ *playlist.Syncer, sources []playlist.Source, err error) {
	for _, file := range o.lists {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		good, bad := playlist.Sources(string(b))
		sources = append(sources, good...)
		for _, line := range bad {
			say("not a link this can read: %s", line)
		}
	}
	if o.up == ".." && o.out != "" && filepath.Clean(o.out) == filepath.Clean(o.music) {
		o.up = "." // the files lie in the library itself, so nothing is above them
	}
	if o.lock, err = alone(o.state); err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil { // the plugin tries again in the same process
			o.lock.Close()
		}
	}()
	memory := filepath.Join(o.state, "sync.json")
	st, err := playlist.Load(memory)
	if err != nil {
		return nil, nil, err
	}
	for _, file := range o.archives {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		maps.Copy(st.Fetched, playlist.Archive(string(b)))
	}
	s := &playlist.Syncer{State: st, Dry: o.dry, Limit: o.limit, Inbox: o.inbox, TakeOver: o.takeOver, Say: say,
		// Without the part of the time that stands still while the computer sleeps.
		Now:  func() time.Time { return time.Now().Round(0) },
		Save: func() error { return library.Save(memory, st) }}
	if o.filing {
		s.Shelf = &shelf.Shelf{Root: o.music, Inbox: o.inbox}
	}
	return s, sources, nil
}

// alone makes sure no other helper uses the folder, as two would overwrite what
// the other remembers. The lock ends with the process, however that ends.
func alone(state string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(state, "lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		f.Close()
		return nil, fmt.Errorf("another helper is running with the folder %s", state)
	}
	return f, nil // some network shares have no locks, which is no reason to stop
}

// scan reads what is in the library now.
func (o *options) scan(ctx context.Context, s *playlist.Syncer, known upload.Artists) error {
	scanner := library.Scanner{Reader: filepath.Join(scripts.Dir, "scan.py"), New: o.fresh, Say: say}
	lib, err := scanner.Library(ctx, o.music, filepath.Join(o.state, "library.json"))
	if err != nil {
		return err
	}
	var thrown *library.Library
	if len(o.removed) > 0 {
		if thrown, err = scanner.Removed(ctx, o.removed, filepath.Join(o.state, "removed.json")); err != nil {
			return err
		}
	}
	if len(known) == 0 {
		var names []string
		for _, f := range lib.Files {
			names = append(names, f.Artists...)
		}
		known = upload.NewArtists(names)
	}
	g, sp := tools()
	if o.spotify == nil {
		o.spotify = sp
	}
	g.Album = o.spotify.Album // it remembers the albums it read
	s.Album = func(t spotify.Track) ([]spotify.Track, error) { return o.spotify.Album(ctx, t) }
	if !o.noBrainz {
		mb := &brainz.Client{HTTP: g.HTTP}
		s.Recording = func(want match.Song) (brainz.Recording, error) { return mb.Of(ctx, want) }
	}
	deezer := &genre.Deezer{HTTP: g.HTTP}
	g.Genres = func(ctx context.Context, t spotify.Track) []string {
		var others []string
		if len(t.Artists) > 0 {
			others = lib.Genres(t.Artists[0])
		}
		return genre.Of(t.Title, others, func() []string {
			found, err := deezer.Genres(ctx, t)
			if err != nil {
				say("no genre for %s: %v", t.Title, err)
			}
			return found
		})
	}
	s.Library, s.Removed, s.Remote = lib, thrown, &remote{g, o.spotify, known, o.inbox}
	if o.filing && !o.dry {
		return writable(o.music) // or songs would pile up in the inbox
	}
	return nil
}

// sync brings the library up to date once with every link in the source lists.
func sync(ctx context.Context, args []string, known upload.Artists) error {
	var o options
	if err := o.flags("sync").Parse(args); err != nil {
		return err
	}
	if err := sameWay("/desk", o.state); err != nil {
		return err
	}
	for _, note := range []string{filepath.Join(o.state, movedNote), filepath.Join("/desk", insideNote), filepath.Join("/desk", movedDir, movedDone)} {
		if taken, err := exists(note); err != nil {
			return err
		} else if taken {
			return errInside
		}
	}
	s, sources, err := o.syncer()
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		return errors.New("no sources: name at least one list with -sources")
	}
	if err := o.scan(ctx, s, known); err != nil {
		return err
	}
	counts, err := s.Run(ctx, sources)
	if o.out != "" {
		err = errors.Join(err, s.Write(o.out, o.up))
	}
	return errors.Join(err, json.NewEncoder(os.Stdout).Encode(counts))
}

type remote struct {
	get     *fetch.Getter
	spotify *spotify.Client
	known   upload.Artists
	inbox   string
}

func (r *remote) Read(ctx context.Context, link string) (string, string, []upload.Track, error) {
	l, err := r.list(ctx, link)
	return l.Name, l.Kind, l.Tracks, err
}

// list reads a link of any site.
func (r *remote) list(ctx context.Context, link string) (upload.List, error) {
	if _, _, ok := spotify.Parse(link); !ok {
		return upload.Read(ctx, link, r.known)
	}
	l, err := r.spotify.Read(ctx, link)
	out := upload.List{Kind: l.Kind, ID: l.ID, Name: l.Name, Skipped: l.Skipped}
	for _, t := range l.Tracks {
		out.Tracks = append(out.Tracks, upload.Track{Track: t, Sure: true})
	}
	return out, err
}

func (r *remote) Get(ctx context.Context, x *playlist.Song) (upload.Track, fetch.Report, error) {
	t := x.Track
	switch {
	case x.Pick != "" && (t.Title == "" || len(t.Artists) == 0):
		// Nobody knows its names yet, so the picked upload has to tell them.
		t.Link = "https://www.youtube.com/watch?v=" + x.Pick
		return r.get.GetUpload(ctx, t, false, r.known, r.inbox)
	case x.Pick != "":
		report, err := r.get.GetPicked(ctx, t.Track, x.Pick, r.inbox)
		return t, report, err
	case t.Link != "":
		return r.get.GetUpload(ctx, t, x.Named, r.known, r.inbox)
	}
	report, err := r.get.Get(ctx, t.Track, x.Beside, r.inbox, x.Not...)
	return t, report, err
}

func (r *remote) Look(ctx context.Context, link string) (upload.Track, error) {
	l, err := upload.Read(ctx, link, r.known)
	if err == nil && len(l.Tracks) != 1 {
		err = errors.New("the upload has no readable details")
	}
	if err != nil {
		return upload.Track{}, err
	}
	return l.Tracks[0], nil
}

func (r *remote) Rename(ctx context.Context, file string, t upload.Track) error {
	return r.get.Rename(ctx, file, t.Track)
}
