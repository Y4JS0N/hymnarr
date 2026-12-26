package main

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
	"time"

	"github.com/Y4JS0N/holyarrs-music-links/internal/fetch"
	"github.com/Y4JS0N/holyarrs-music-links/internal/genre"
	"github.com/Y4JS0N/holyarrs-music-links/internal/library"
	"github.com/Y4JS0N/holyarrs-music-links/internal/playlist"
	"github.com/Y4JS0N/holyarrs-music-links/internal/shelf"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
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
	set.BoolVar(&o.dry, "dry", false, "download nothing, only say what would happen")
	return set
}

func say(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }

// syncer is ready for a run once scan has read the library.
func (o *options) syncer() (*playlist.Syncer, []playlist.Source, error) {
	var sources []playlist.Source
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
	s := &playlist.Syncer{State: st, Now: time.Now, Dry: o.dry, Limit: o.limit, Inbox: o.inbox, TakeOver: o.takeOver, Say: say,
		Save: func() error { return library.Save(memory, st) }}
	if o.filing {
		s.Shelf = &shelf.Shelf{Root: o.music, Inbox: o.inbox}
	}
	return s, sources, nil
}

// scan reads what is in the library now.
func (o *options) scan(ctx context.Context, s *playlist.Syncer, known upload.Artists) error {
	scanner := library.Scanner{Reader: "/usr/local/lib/scan.py", New: o.fresh, Say: say}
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
	s.Library, s.Removed, s.Remote = lib, thrown, &remote{g, sp, known, o.inbox}
	return nil
}

// sync brings the library up to date once with every link in the source lists.
func sync(ctx context.Context, args []string, known upload.Artists) error {
	var o options
	if err := o.flags("sync").Parse(args); err != nil {
		return err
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
	case x.Pick != "":
		report, err := r.get.GetPicked(ctx, t.Track, x.Pick, r.inbox)
		return t, report, err
	case t.Link != "":
		return r.get.GetUpload(ctx, t, x.Named, r.known, r.inbox)
	}
	report, err := r.get.Get(ctx, t.Track, r.inbox, x.Not...)
	return t, report, err
}

func (r *remote) Rename(ctx context.Context, file string, t upload.Track) error {
	return r.get.Rename(ctx, file, t.Track)
}
