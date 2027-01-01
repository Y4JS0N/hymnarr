// Package desk is the folder through which the page in HolyArrs and the helper
// talk. The page leaves notes in it, the helper answers and says how things
// stand. That way neither needs a way to the other over the network.
package desk

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/twins"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

// Sync asks for a run now. It is no wish about a song, so package playlist
// does not know it.
const Sync = "sync"

// Move asks the helper to hand its work over to the plugin.
const Move = "move"

// Talk goes up by one when the plugin and the helper, which are updated apart
// from each other, change what they say to each other.
const Talk = 1

// Status is all the page shows.
type Status struct {
	Talk    int               `json:"talk"` // of the helper; 0 before there was such a number
	Version string            `json:"version"`
	Alive   time.Time         `json:"alive"` // the helper runs if this is recent
	Running bool              `json:"running"`
	Doing   string            `json:"doing,omitempty"`
	Counts  playlist.Counts   `json:"counts"`
	Last    time.Time         `json:"last,omitzero"`
	Next    time.Time         `json:"next,omitzero"`
	Refused bool              `json:"refused,omitempty"` // YouTube takes the helper for a robot
	Error   string            `json:"error,omitempty"`
	Skipped []string          `json:"skipped,omitempty"` // what could not be read in the library
	Proxy   bool              `json:"proxy,omitempty"`   // it goes through a proxy
	Spotify bool              `json:"spotify"`           // it has a key for Spotify
	Moves   bool              `json:"moves,omitempty"`   // it can hand its work over to the plugin
	Stays   bool              `json:"stays,omitempty"`   // it cannot, as it files no songs
	Moved   bool              `json:"moved,omitempty"`   // it has done so
	Lists   []List            `json:"lists"`
	Songs   []Song            `json:"songs"`
	Filed   []Song            `json:"filed"`   // the newest in the library
	Strange []Song            `json:"strange"` // whose file may be another song
	Answers map[string]string `json:"answers"` // what became of the last notes, empty for well
	Twins   []twins.Group     `json:"twins"`   // songs with more than one file; null until the library is read
	Double  int               `json:"double"`  // how many such songs there are, also those left out of Twins
}

type List struct {
	Name  string    `json:"name"`
	Link  string    `json:"link"`
	Kind  string    `json:"kind"`
	Songs int       `json:"songs"`
	Here  int       `json:"here"`
	Gone  int       `json:"gone"`
	Read  time.Time `json:"read,omitzero"`
	Error string    `json:"error,omitempty"`
}

// Song is one that is not in the library, or was filed from here.
type Song struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Artists  []string        `json:"artists"`
	Seconds  float64         `json:"seconds,omitempty"`
	State    string          `json:"state"`
	Error    string          `json:"error,omitempty"`
	Next     time.Time       `json:"next,omitzero"`
	Filed    time.Time       `json:"filed,omitzero"`
	Asked    bool            `json:"asked,omitempty"`
	Offer    *ytmusic.Result `json:"offer,omitempty"`
	Doubt    string          `json:"doubt,omitempty"` // why its names may be wrong
	Upload   string          `json:"upload,omitempty"`
	Uploader string          `json:"uploader,omitempty"`
	Link     string          `json:"link,omitempty"`
	List     string          `json:"list,omitempty"`
	File     string          `json:"file,omitempty"` // in the library, for a strange one
}

const (
	newest    = 50
	mostTwins = 200 // the page loads all of them at once
)

// Repeat takes in the songs that are in the library more than once.
func (s *Status) Repeat(found []twins.Group) {
	s.Double = len(found)
	s.Twins = append([]twins.Group{}, found[:min(len(found), mostTwins)]...)
}

func show(l *playlist.List, x *playlist.Song) Song {
	return Song{ID: x.ID, Title: x.Title, Artists: x.Artists, Seconds: x.Seconds, State: x.State, Error: x.Error, Next: x.Next, Filed: x.Filed,
		Asked: x.Soon, Offer: x.Offer, Upload: x.Upload, Uploader: x.Uploader, Link: x.Link, List: cmp.Or(l.Name, l.Title)}
}

// Describe fills in the lists and songs.
func (s *Status) Describe(st *playlist.State) {
	s.Lists, s.Songs, s.Filed, s.Strange = []List{}, []Song{}, []Song{}, []Song{}
	seen := map[string]bool{}
	for _, l := range st.Lists {
		if l.Off {
			continue
		}
		v := List{Name: cmp.Or(l.Name, l.Title), Link: l.Link, Kind: l.Kind, Songs: len(l.Songs), Read: l.Read, Error: l.Error}
		for _, x := range l.Songs {
			switch x.State {
			case playlist.Here:
				v.Here++
			case playlist.Gone:
				v.Gone++
			}
			// Nobody waits for a song that left the list, unless another list has it.
			if seen[x.ID] || x.Waits() && x.Left {
				continue
			}
			seen[x.ID] = true
			y := show(l, x)
			if x.State != playlist.Here {
				s.Songs = append(s.Songs, y)
			} else if x.Strange {
				y.File = x.Path
				s.Strange = append(s.Strange, y)
			} else if !x.Filed.IsZero() {
				if !x.Sure && !x.Named {
					y.Doubt = cmp.Or(x.Why, "the names are a guess")
				}
				s.Filed = append(s.Filed, y)
			}
		}
		s.Lists = append(s.Lists, v)
	}
	// What was removed can be fetched again, also when its link was dropped.
	for _, l := range st.Lists {
		if !l.Off {
			continue
		}
		for _, x := range l.Songs {
			if !seen[x.ID] && x.State != playlist.Here && (x.State == playlist.Gone || x.Want) {
				seen[x.ID] = true
				s.Songs = append(s.Songs, show(l, x))
			}
		}
	}
	slices.SortStableFunc(s.Filed, func(a, b Song) int { return b.Filed.Compare(a.Filed) })
	kept := s.Filed[:0]
	for i, x := range s.Filed { // what a person should look at never drops off the end
		if i < newest || x.Doubt != "" {
			kept = append(kept, x)
		}
	}
	s.Filed = kept
}

// Settings are what the owner chose on the Plugins page.
type Settings struct {
	Proxy string `json:"proxy"` // empty for a straight connection
	Limit int    `json:"limit"` // the most downloads in one run, 0 for no limit
	Pause int    `json:"pause"` // seconds between two downloads
	Hours int    `json:"hours"` // between two runs
}

// SaveSettings is for the plugin. The file may hold a password, so only its
// owner may read it.
func SaveSettings(dir string, s Settings) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, settingsFile)
	if old, err := os.ReadFile(path); err == nil && string(old) == string(b) {
		return nil
	}
	return library.ReplaceMode(path, b, 0o600)
}

// ReadSettings is for the helper. found is false when there are none.
func ReadSettings(dir string) (s Settings, found bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return s, false, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return s, false, errors.New("the settings cannot be read")
	}
	// The upper ends keep sums with these far from what a time can hold.
	s.Limit, s.Pause, s.Hours = min(max(s.Limit, 0), 1_000_000), min(max(s.Pause, 0), 3600), min(max(s.Hours, 1), 365*24)
	return s, true, nil
}

const (
	settingsFile = "settings.json"
	statusFile   = "status.json"
	notes        = "notes"
	noteMax      = 16 << 10
	statusMax    = 16 << 20
)

// Publish writes the status for the page.
func Publish(dir string, s *Status) error { return library.Save(filepath.Join(dir, statusFile), s) }

// Read is the page's side of Publish. A helper that never ran gives an empty status.
func Read(dir string) (Status, error) {
	var s Status
	f, err := os.Open(filepath.Join(dir, statusFile))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return s, err
	}
	defer f.Close()
	return s, json.NewDecoder(io.LimitReader(f, statusMax)).Decode(&s)
}

// NoteID is the shape of a note's id, which is also its file's name.
var NoteID = regexp.MustCompile(`^[a-z0-9]{8,32}$`)

// Leave puts a note in the folder for the helper.
func Leave(dir, id string, a playlist.Ask) error {
	if !NoteID.MatchString(id) {
		return errors.New("the note has no proper id")
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if len(b) > noteMax {
		return errors.New("the note is too long")
	}
	if err := os.MkdirAll(filepath.Join(dir, notes), 0o755); err != nil {
		return err
	}
	return library.Replace(filepath.Join(dir, notes, id+".json"), b)
}

// ErrStuck means the note would be read for ever.
var ErrStuck = errors.New("the helper may not remove notes from the shared folder; run it as the same user as HolyArrs")

// Take hands over each note in the order they were left. A note is removed
// before it is acted on, so one that ends the helper is not met again. One that
// cannot be removed is not acted on: do hears of it, each time anew.
func Take(dir string, do func(id string, a playlist.Ask, err error)) error {
	entries, err := os.ReadDir(filepath.Join(dir, notes))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	type note struct {
		id   string
		left time.Time
	}
	var all []note
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		info, err := e.Info()
		if ok && err == nil && info.Mode().IsRegular() && NoteID.MatchString(id) {
			all = append(all, note{id, info.ModTime()})
		}
	}
	slices.SortFunc(all, func(a, b note) int { return cmp.Or(a.left.Compare(b.left), strings.Compare(a.id, b.id)) })
	for _, n := range all {
		path := filepath.Join(dir, notes, n.id+".json")
		b, err := readNote(path)
		var a playlist.Ask
		if err == nil {
			err = json.Unmarshal(b, &a)
		}
		if os.Remove(path) != nil {
			err = ErrStuck
		}
		do(n.id, a, err)
	}
	return nil
}

func readNote(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, noteMax+1))
	if err == nil && len(b) > noteMax {
		err = errors.New("the note is too long")
	}
	return b, err
}
