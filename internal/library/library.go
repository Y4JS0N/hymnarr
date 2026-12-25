// Package library knows which songs are on disk. Tags are read once per file
// and remembered, since a library on a network share takes minutes to read.
package library

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
)

// File is one song on disk. Path is relative to the library folder.
type File struct {
	Path    string   `json:"path"`
	Size    int64    `json:"size"`
	Changed int64    `json:"changed"`
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Seconds float64  `json:"seconds"`
	ISRC    string   `json:"isrc,omitempty"`
	Upload  string   `json:"upload,omitempty"` // the video it was made from
	Error   string   `json:"error,omitempty"`
}

// Library is ready to be asked for songs.
type Library struct {
	Files    []File
	prepared []match.Prepared
	paths    map[string]bool
	uploads  map[string]int
}

func New(files []File) *Library {
	l := &Library{Files: files, paths: map[string]bool{}, uploads: map[string]int{}}
	for i, f := range files {
		l.paths[f.Path] = true
		if f.Upload != "" {
			l.uploads[f.Upload] = i
		}
		l.prepared = append(l.prepared, match.Prepare(match.Song{Title: f.Title, Artists: f.Artists, Seconds: f.Seconds, ISRC: f.ISRC}))
	}
	return l
}

// Has says whether a file is there.
func (l *Library) Has(path string) bool { return l.paths[path] }

// Upload finds the song made from exactly this video.
func (l *Library) Upload(id string) (string, bool) {
	i, ok := l.uploads[id]
	if !ok {
		return "", false
	}
	return l.Files[i].Path, true
}

// Find returns the file that is surely this song.
func (l *Library) Find(s match.Song) (string, bool) {
	i, _ := match.Best(s, l.prepared)
	if i < 0 {
		return "", false
	}
	return l.Files[i].Path, true
}

var sound = []string{".opus", ".ogg", ".mp3", ".m4a", ".flac", ".aac", ".wma", ".wav", ".aiff", ".alac"}

// ErrShrunk means most songs are gone, as when a network share is not mounted.
// Going on would download all of them again.
var ErrShrunk = errors.New("most of the library is missing, so its disk is probably not there")

// Scan reads the library folder. memory is the file that keeps what was read
// before; reader is the path of scan.py.
func Scan(ctx context.Context, root, memory, reader string) (*Library, error) {
	var before []File
	if b, err := os.ReadFile(memory); err == nil {
		if err := json.Unmarshal(b, &before); err != nil {
			return nil, fmt.Errorf("%s is damaged: %w", memory, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	known := map[string]File{}
	for _, f := range before {
		known[f.Path] = f
	}
	var files []File
	var fresh []int
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != root && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !slices.Contains(sound, strings.ToLower(filepath.Ext(path))) {
			return ctx.Err()
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // moved while the folder was read
		} else if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		f := File{Path: filepath.ToSlash(rel), Size: info.Size(), Changed: info.ModTime().Unix()}
		if k, ok := known[f.Path]; ok && k.Size == f.Size && k.Changed == f.Changed {
			f = k
		} else {
			fresh = append(fresh, len(files))
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("cannot read the library: %w", err)
	}
	if len(before) > 20 && len(files) < len(before)/2 {
		return nil, fmt.Errorf("%w: %d songs before, %d now", ErrShrunk, len(before), len(files))
	}
	if err := read(ctx, root, reader, files, fresh); err != nil {
		return nil, err
	}
	return New(files), Save(memory, files)
}

func read(ctx context.Context, root, reader string, files []File, fresh []int) error {
	if len(fresh) == 0 {
		return nil
	}
	var in strings.Builder
	at := map[string]int{}
	for _, i := range fresh {
		path := filepath.Join(root, filepath.FromSlash(files[i].Path))
		at[path] = i
		line, _ := json.Marshal(path)
		in.Write(append(line, '\n'))
	}
	cmd := exec.CommandContext(ctx, "python3", reader)
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	lines, count := bufio.NewScanner(out), 0
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var f File
		if json.Unmarshal(lines.Bytes(), &f) != nil {
			continue
		}
		i, ok := at[f.Path]
		if !ok {
			continue
		}
		f.Path, f.Size, f.Changed = files[i].Path, files[i].Size, files[i].Changed
		files[i] = f
		count++
	}
	if err := errors.Join(lines.Err(), cmd.Wait()); err != nil {
		return fmt.Errorf("cannot read the tags: %w", err)
	}
	if count != len(fresh) {
		return fmt.Errorf("the tags of %d songs could not be read", len(fresh)-count)
	}
	return nil
}

// Save writes v as JSON so that a crash leaves the old file or the new one.
func Save(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return Replace(path, b)
}

// Replace writes a whole file at once.
func Replace(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err := errors.Join(err, f.Chmod(0o644), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
