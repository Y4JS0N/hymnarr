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
	"github.com/Y4JS0N/holyarrs-music-links/internal/library"
	"github.com/Y4JS0N/holyarrs-music-links/internal/playlist"
	"github.com/Y4JS0N/holyarrs-music-links/internal/shelf"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
)

type files []string

func (f *files) String() string     { return strings.Join(*f, " ") }
func (f *files) Set(s string) error { *f = append(*f, s); return nil }

// sync brings the library up to date with every link in the source lists.
func sync(ctx context.Context, args []string, known upload.Artists) error {
	var lists, archives files
	set := flag.NewFlagSet("sync", flag.ContinueOnError)
	set.Var(&lists, "sources", "file with one link per line, or \"name | link\"; may be repeated")
	set.Var(&archives, "archive", "list of earlier downloads of spotdl or yt-dlp, which are not fetched again; may be repeated")
	music := set.String("library", "/music", "the music library, only read unless -file is given")
	filing := set.Bool("file", false, "move downloads to their place in the library")
	inbox := set.String("inbox", "/inbox", "folder for downloads")
	state := set.String("state", "/state", "folder for what is remembered between runs")
	out := set.String("playlists", "", "folder for the .m3u files; none are written without it")
	up := set.String("up", "..", "way from that folder to the library")
	removed := set.String("removed", "", "folder of songs someone threw out; those are never fetched again")
	limit := set.Int("limit", 0, "the most downloads in this run; 0 means no limit")
	dry := set.Bool("dry", false, "download nothing, only say what would happen")
	if err := set.Parse(args); err != nil {
		return err
	}
	var sources []playlist.Source
	for _, file := range lists {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		good, bad := playlist.Sources(string(b))
		sources = append(sources, good...)
		for _, line := range bad {
			fmt.Fprintln(os.Stderr, "not a link this can read:", line)
		}
	}
	if len(sources) == 0 {
		return errors.New("no sources: name at least one list with -sources")
	}
	memory := filepath.Join(*state, "sync.json")
	st, err := playlist.Load(memory)
	if err != nil {
		return err
	}
	for _, file := range archives {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		maps.Copy(st.Fetched, playlist.Archive(string(b)))
	}
	lib, err := library.Scan(ctx, *music, filepath.Join(*state, "library.json"), "/usr/local/lib/scan.py")
	if err != nil {
		return err
	}
	var thrown *library.Library
	if *removed != "" {
		if thrown, err = library.Scan(ctx, *removed, filepath.Join(*state, "removed.json"), "/usr/local/lib/scan.py"); err != nil {
			return err
		}
	}
	var names []string
	for _, f := range lib.Files {
		names = append(names, f.Artists...)
	}
	if len(known) == 0 {
		known = upload.NewArtists(names)
	}
	g, sp := tools()
	s := &playlist.Syncer{State: st, Library: lib, Removed: thrown, Remote: &remote{g, sp, known, *inbox}, Now: time.Now, Dry: *dry, Limit: *limit, Inbox: *inbox,
		Save: func() error { return library.Save(memory, st) },
		Say:  func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }}
	if *filing {
		s.Shelf = &shelf.Shelf{Root: *music, Inbox: *inbox}
	}
	counts, err := s.Run(ctx, sources)
	if *out != "" {
		err = errors.Join(err, s.Write(*out, *up))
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
	if _, _, ok := spotify.Parse(link); !ok {
		l, err := upload.Read(ctx, link, r.known)
		return l.Name, l.Kind, l.Tracks, err
	}
	l, err := r.spotify.Read(ctx, link)
	var out []upload.Track
	for _, t := range l.Tracks {
		out = append(out, upload.Track{Track: t, Sure: true})
	}
	return l.Name, l.Kind, out, err
}

func (r *remote) Get(ctx context.Context, t upload.Track) (upload.Track, fetch.Report, error) {
	if t.Link != "" {
		return r.get.GetUpload(ctx, t, false, r.known, r.inbox)
	}
	report, err := r.get.Get(ctx, t.Track, r.inbox)
	return t, report, err
}
