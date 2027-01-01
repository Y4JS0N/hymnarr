package playlist

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// Ask is one thing a person wants done. Song is the id of a song.
type Ask struct {
	Do      string   `json:"do"`
	Link    string   `json:"link,omitempty"`
	Name    string   `json:"name,omitempty"`
	Song    string   `json:"song,omitempty"`
	Title   string   `json:"title,omitempty"`
	Artists []string `json:"artists,omitempty"`
}

// The things to ask for.
const (
	Add    = "add"    // keep in step with Link, shown as Name
	Drop   = "drop"   // no longer keep in step with Link; its songs stay
	Pick   = "pick"   // use the offered upload, or the one behind Link
	Refuse = "refuse" // the offered upload is another song; look for one more
	Skip   = "skip"   // never fetch the song
	Bring  = "bring"  // fetch the song although it was removed once
	Retry  = "retry"  // do not wait for the next turn
	Rename = "name"   // the song is called Title and is by Artists
	Right  = "right"  // the guessed names are right
	Same   = "same"   // the strange file is this song
	Other  = "other"  // the strange file is another song, so fetch this one
)

const longest = 300 // letters in a name

// Do carries out what was asked. again says whether a run has something new to do.
func (s *Syncer) Do(ctx context.Context, a Ask) (again bool, err error) {
	if a.Do == Add || a.Do == Drop {
		return s.source(a)
	}
	// The song can be on more than one list. Those it left and dropped links come
	// last, as they are not kept up to date.
	var same, left, old []*Song
	for _, l := range s.State.Lists {
		for _, x := range l.Songs {
			if x.ID == a.Song && l.Off {
				old = append(old, x)
			} else if x.ID == a.Song && x.Left {
				left = append(left, x)
			} else if x.ID == a.Song {
				same = append(same, x)
			}
		}
	}
	count := cmp.Or(len(same), len(left), len(old))
	same = slices.Concat(same, left, old)
	if len(same) == 0 {
		return false, errors.New("this song is on no list any more")
	}
	// They are the same but for their place on the list.
	x := *same[0]
	switch a.Do {
	case Pick:
		id := ""
		if a.Link != "" {
			clean, _ := upload.Parse(a.Link)
			if id = upload.Single(clean); id == "" {
				return false, errors.New("this is no link to one YouTube video")
			}
		} else if x.Offer != nil {
			id = x.Offer.ID
		}
		if id == "" || x.State == Here || x.State == Got {
			return false, errors.New("this song needs no upload")
		}
		x.Pick, x.State, x.Error, x.Tries, x.Next, again = id, "", "", 0, time.Time{}, true
		x.Artist = "" // the picked upload may be by another one
	case Refuse:
		if x.Offer == nil {
			return false, errors.New("this song has no upload to turn down")
		}
		x.Not = append(x.Not[:len(x.Not):len(x.Not)], x.Offer.ID)
		x.Offer, x.State, x.Error, x.Next, again = nil, "", "", time.Time{}, true
	case Skip:
		if x.State == Here || x.State == Got {
			return false, errors.New("this song is in the library; remove it there")
		}
		s.fetched(&x)
		x.State, x.Offer, x.Error, x.Want, x.Pick = Gone, nil, "", false, ""
	case Bring:
		if x.State != Gone {
			return false, errors.New("this song was not removed")
		}
		x.Want, x.State, x.Error, x.Tries, x.Next, again = true, "", "", 0, time.Time{}, true
	case Retry:
		if x.State != Failed && x.State != NoMatch {
			return false, errors.New("this song is not waiting for another try")
		}
		x.State, x.Error, x.Next, again = "", "", time.Time{}, true
	case Same:
		if !x.Strange {
			return false, errors.New("this song is settled")
		}
		x.Agreed, x.Strange = x.Path, false
	case Other:
		if !x.Strange {
			return false, errors.New("this song is settled")
		}
		// Want, as it counts as fetched before.
		x.Wrong = x.Path
		x.Want, x.State, x.Path, x.Strange, x.Known, x.Error, x.Tries, x.Next, again = true, "", "", false, nil, "", 0, time.Time{}, true
	case Right, Rename:
		if err := s.name(ctx, &x, a); err != nil {
			return false, err
		}
		if s.State.Fetched[x.ID] {
			s.fetched(&x) // under its new names
		}
	default:
		return false, fmt.Errorf("nobody knows how to %q", a.Do)
	}
	x.Soon = again || x.Soon && a.Do != Skip
	for i, y := range same {
		y.become(&x)
		// Only the best of them keep the wish, or the song would still come for a
		// dropped link when the list that has it is dropped too.
		if i >= count {
			y.Want, y.Soon, y.Pick = false, false, ""
		}
	}
	if a.Do == Same { // the answer may settle the song's other ids too
		if s.past.at == nil { // no run since the start
			s.recall()
		}
		for _, l := range s.State.Lists {
			for _, y := range l.Songs {
				if y.Strange && y.State == Here && y.Path == x.Path {
					y.Rules = 0
					s.compare(y)
				}
			}
		}
	}
	return again, s.Save()
}

func (s *Syncer) source(a Ask) (bool, error) {
	link, ok := clean(strings.TrimSpace(a.Link))
	if !ok {
		return false, errors.New("this is no link to a song, album or playlist it can read")
	}
	src := Source{Name: oneLine(a.Name), Link: link}
	if len(src.Name) > longest {
		return false, errors.New("the name is too long")
	}
	if a.Do == Add {
		link = s.State.spelling(link)
	}
	src.Link = link
	for _, l := range s.State.Lists {
		if l.Link != link {
			continue
		}
		if a.Do == Drop {
			l.Off = true
			for _, x := range l.Songs { // what was asked back and has not come is removed again
				if x.Want && x.State != Here && x.State != Got {
					x.State, x.Error, x.Offer, x.Next = Gone, "", nil, time.Time{}
				}
				x.Want, x.Soon, x.Pick = false, false, ""
			}
			return false, s.Save()
		}
		if !l.Off {
			return false, errors.New("this link is on the list already")
		}
		l.Off, l.Read, l.tried, l.Error = false, time.Time{}, time.Time{}, ""
		if src.Name != "" {
			l.Name = src.Name
		}
		return true, s.Save()
	}
	if a.Do == Drop {
		return false, errors.New("this link is not on the list")
	}
	s.list(src)
	return true, s.Save()
}

// spelling is how the link is known here. Names on YouTube and SoundCloud are
// the same in capitals, but the ids of videos and playlists are not.
func (st *State) spelling(link string) string {
	known := ""
	for _, l := range st.Lists {
		if l.Link == link {
			return link
		}
		if strings.EqualFold(l.Link, link) && (strings.HasPrefix(link, "https://www.youtube.com/@") || strings.HasPrefix(link, "https://soundcloud.com/")) {
			known = l.Link
		}
	}
	return cmp.Or(known, link)
}

// name settles what a song is called, and moves it if it is in the library.
func (s *Syncer) name(ctx context.Context, x *Song, a Ask) error {
	if a.Do == Right {
		x.Named, x.Sure = true, true
		return nil
	}
	t := x.Track
	t.Title, t.Artists = oneLine(a.Title), nil
	for _, n := range a.Artists {
		if n = oneLine(n); n != "" {
			t.Artists = append(t.Artists, n)
		}
	}
	if t.Title == "" || len(t.Artists) == 0 {
		return errors.New("a song needs a title and an artist")
	}
	if len(t.Title) > longest || len(strings.Join(t.Artists, "")) > longest {
		return errors.New("the name is too long")
	}
	// Uploads get their first artist as the album's artist too.
	if len(x.Artists) == 0 || t.AlbumArtist == "" || t.AlbumArtist == x.Artists[0] {
		t.AlbumArtist = t.Artists[0]
	}
	t.Sure = true
	if x.State == Here && x.Filed.IsZero() {
		return errors.New("this song was not filed from here, so its tags are left alone")
	}
	if x.State == Got {
		return errors.New("this song is being filed; try again in a moment")
	}
	if x.State == Here {
		if s.Shelf == nil || s.Dry {
			return errors.New("the library may only be read")
		}
		path, err := s.Shelf.Move(x.Path, t, s.Library, func(file string) error { return s.Remote.Rename(ctx, file, t) })
		if err != nil {
			return err
		}
		x.Path = path
	}
	x.Track, x.Named = t, true
	return nil
}

// Active are the links to keep in step with.
func (st *State) Active() (out []Source) {
	for _, l := range st.Lists {
		if !l.Off {
			out = append(out, l.Source)
		}
	}
	return out
}
