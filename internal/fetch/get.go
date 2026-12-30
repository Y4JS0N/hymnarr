package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Y4JS0N/hymnarr/internal/child"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/route"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

// Getter downloads songs with yt-dlp and ffmpeg, which must be on the PATH.
type Getter struct {
	HTTP   *http.Client
	Search Searcher
	Tagger string // path of tag.py
	Lyrics string // LRCLIB address; empty means the public one
	// Genres names the genres of a song; it may be nil.
	Genres func(ctx context.Context, t spotify.Track) []string
	// Album lists all songs on the album of a song; it may be nil.
	Album func(ctx context.Context, t spotify.Track) ([]spotify.Track, error)
}

// Report says what was done for one song.
type Report struct {
	Path   string   `json:"path"`
	Source Found    `json:"source"`
	Gain   float64  `json:"gain_db"`
	Lyrics string   `json:"lyrics"` // synced, plain or none
	Genres []string `json:"genres,omitempty"`
	Notes  []string `json:"notes,omitempty"`
}

var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// Get finds, downloads and tags one song inside dir. A missing cover or
// missing lyrics is a note; anything wrong with the audio is an error. Beside
// are other songs of the same album, if any are known.
func (g *Getter) Get(ctx context.Context, t spotify.Track, beside []spotify.Track, dir string, not ...string) (Report, error) {
	if n, ok := left(dir, t.ID, func(n note) bool {
		return sameNames(n.Track.Track, t) && !slices.Contains(not, n.Report.Source.ID)
	}); ok {
		return n.Report, nil
	}
	found, err := Find(ctx, g.Search, match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds, ISRC: t.ISRC}, &Place{t, beside, g.Album}, not...)
	r := Report{Source: found}
	if err != nil {
		return r, err
	}
	return g.from(ctx, r, t, dir)
}

// GetPicked downloads the upload a person picked for the song.
func (g *Getter) GetPicked(ctx context.Context, t spotify.Track, id, dir string) (Report, error) {
	if n, ok := left(dir, t.ID, func(n note) bool { return sameNames(n.Track.Track, t) && n.Report.Source.ID == id }); ok {
		return n.Report, nil
	}
	return g.from(ctx, Report{Source: Found{Result: ytmusic.Result{ID: id}, Score: 1}}, t, dir)
}

func (g *Getter) from(ctx context.Context, r Report, t spotify.Track, dir string) (Report, error) {
	found := r.Source
	if !videoID.MatchString(found.ID) {
		return r, errors.New("YouTube gave an unusable video id")
	}
	link := "https://music.youtube.com/watch?v=" + found.ID
	return g.finish(ctx, r, dir, t.ID, link, func(work string) (upload.Track, float64, error) {
		song := upload.Track{Track: t}
		if found.Seconds == 0 {
			data, err := os.ReadFile(filepath.Join(work, "song.info.json"))
			if err != nil {
				return song, 0, err
			}
			full, err := upload.One(data, nil)
			return song, full.Seconds, err
		}
		return song, found.Seconds, nil
	})
}

// GetUpload downloads exactly the upload behind the link and never looks for
// another one: someone chose this remix. Unless a person has already said what
// the song is, its names are read again from the upload's full details, which
// say more than a playlist does.
func (g *Getter) GetUpload(ctx context.Context, t upload.Track, checked bool, known upload.Artists, dir string) (upload.Track, Report, error) {
	link, ok := upload.Parse(t.Link)
	if !ok {
		return t, Report{}, errors.New("not a link to an upload")
	}
	id := t.ID
	if n, ok := left(dir, id, func(n note) bool { return n.Link == link && (!checked || sameNames(n.Track.Track, t.Track)) }); ok {
		return n.Track, n.Report, nil
	}
	r, err := g.finish(ctx, Report{}, dir, id, link, func(work string) (upload.Track, float64, error) {
		data, err := os.ReadFile(filepath.Join(work, "song.info.json"))
		if err != nil {
			return t, 0, err
		}
		full, err := upload.One(data, known)
		if err != nil {
			return t, 0, err
		}
		switch {
		case checked:
			if t.Cover == "" {
				t.Cover = full.Cover
			}
			if t.Date == "" {
				t.Date = full.Date
			}
		default:
			if t.Number > 0 && t.Album != "" { // the place on the album it was read from
				full.Album, full.Number = t.Album, t.Number
			}
			t = full
		}
		t.Seconds = full.Seconds
		return t, full.Seconds, nil
	})
	r.Source = source(t)
	return t, r, err
}

func source(t upload.Track) Found {
	return Found{Result: ytmusic.Result{ID: t.ID, Title: t.Upload, Artists: []string{t.Uploader}, Seconds: t.Seconds, Video: true}, Score: 1}
}

// Rename changes the names in a song's tags and leaves the rest as it is.
func (g *Getter) Rename(ctx context.Context, file string, t spotify.Track) error {
	return g.tag(ctx, map[string]any{"file": file, "track": t, "names_only": true})
}

func (g *Getter) tag(ctx context.Context, job map[string]any) error {
	b, err := json.Marshal(job)
	if err != nil {
		return err
	}
	_, _, err = runWith(ctx, bytes.NewReader(b), "python3", g.Tagger)
	return err
}

// ytdlp are the arguments for downloading one link into the folder.
func ytdlp(work, link string) []string {
	return []string{"--ignore-config", "--ies", upload.Sites, "--no-playlist", "--no-progress", "--quiet", "--no-warnings", "--socket-timeout", "30",
		// ffmpeg ignores some kinds of proxy, so it must not load anything
		// itself. Streams in odd formats are handed to it all the same, and
		// then it may open files only.
		"--downloader", "native", "--downloader-args", "ffmpeg_i:-protocol_whitelist file,pipe",
		// Live streams always go to ffmpeg, and have no end.
		"--match-filters", "!is_live & live_status!=?is_upcoming & live_status!=?post_live",
		// SoundCloud gives the first 30 seconds of a song it wants money for.
		"-f", "bestaudio[acodec=opus][format_id!*=preview]/bestaudio[format_id!*=preview]", "-x", "--audio-format", "opus", "--write-info-json",
		"-o", filepath.Join(work, "song.%(ext)s"), "--", link}
}

// finish downloads the link, checks the sound and files it. describe names the
// song once the download is there, and says how long it must be. id is what the
// song is known by to whoever asked for it.
func (g *Getter) finish(ctx context.Context, r Report, dir, id, link string, describe func(work string) (upload.Track, float64, error)) (Report, error) {
	work, done, err := workFolder(dir)
	if err != nil {
		return r, err
	}
	defer done()
	if err := upload.Stays(ctx, g.HTTP, link); err != nil {
		return r, fmt.Errorf("download: %w", err)
	}
	if _, err := run(ctx, "yt-dlp", ytdlp(work, link)...); err != nil {
		return r, fmt.Errorf("download: %w", upload.Reason(err.Error()))
	}
	song := filepath.Join(work, "song.opus")
	if _, err := os.Stat(song); errors.Is(err, fs.ErrNotExist) {
		return r, errors.New("download: this is a live stream, not a finished song") // skipped without an error
	}
	full, expected, err := describe(work)
	if err != nil {
		return r, fmt.Errorf("details: %w", err)
	}
	t := full.Track
	if strings.TrimSpace(t.Title) == "" || len(t.Artists) == 0 {
		return r, errors.New("the song has no title or no artist")
	}
	seconds, err := duration(ctx, song)
	if err != nil {
		return r, fmt.Errorf("the download is not playable audio: %w", err)
	}
	// YouTube sometimes serves a cut or a preview. The site promised a length.
	if math.Abs(seconds-expected) > 5 {
		return r, fmt.Errorf("the download is %.0f seconds long, expected %.0f", seconds, expected)
	}
	if r.Gain, err = gain(ctx, song); err != nil {
		return r, fmt.Errorf("volume: %w", err)
	}
	cover := ""
	if t.Cover != "" {
		cover = filepath.Join(work, "cover.jpg")
		if err := g.cover(ctx, t.Cover, cover); err != nil {
			cover = ""
			r.Notes = append(r.Notes, "no cover: "+err.Error())
		}
	}
	text, kind, err := g.lyrics(ctx, t)
	if err != nil {
		r.Notes = append(r.Notes, "no lyrics: "+err.Error())
	}
	r.Lyrics = kind
	if g.Genres != nil {
		r.Genres = g.Genres(ctx, t)
	}
	if err := g.tag(ctx, map[string]any{"genres": r.Genres, "file": song, "cover": cover, "lyrics": text, "gain": r.Gain, "source": link, "track": t}); err != nil {
		return r, fmt.Errorf("tags: %w", err)
	}
	n := note{Link: link, Track: full, Report: r}
	if n.Report.Source.ID == "" {
		n.Report.Source = source(full)
	}
	if r.Path, err = keep(song, dir, id, n); err != nil {
		return r, fmt.Errorf("save: %w", err)
	}
	return r, nil
}

// pictures says whether the address is where Spotify, YouTube, SoundCloud or
// Bandcamp keep their covers. An upload must not name another one, which could
// be a device in the owner's network.
func pictures(u *url.URL) bool {
	host := strings.ToLower(u.Host)
	return slices.ContainsFunc([]string{"scdn.co", "spotifycdn.com", "ytimg.com", "ggpht.com", "googleusercontent.com", "sndcdn.com", "bcbits.com"},
		func(site string) bool { return strings.HasSuffix(host, "."+site) })
}

// cover saves a picture as a square JPEG. Video pictures are wide: the middle
// is the album art on releases, and the subject on most others.
func (g *Getter) cover(ctx context.Context, from, to string) error {
	if u, err := url.Parse(from); err != nil || u.Scheme != "https" || !pictures(u) {
		return errors.New("its address is not a known one")
	}
	raw := to + ".raw"
	if err := g.save(ctx, from, raw); err != nil {
		return err
	}
	_, err := run(ctx, "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-i", raw, "-frames:v", "1",
		"-vf", "crop='min(iw,ih)':'min(iw,ih)',scale='min(1000,iw)':-1", "-q:v", "3", to)
	return err
}

var unsafe = regexp.MustCompile(`[\\/<>:"?*|\x00-\x1f]`)

// FileName makes a name every disk and Windows share accepts.
func FileName(s string) string {
	s = strings.TrimSpace(unsafe.ReplaceAllString(s, "_"))
	for len(s) > 180 {
		r := []rune(s)
		s = string(r[:len(r)-1])
	}
	s = strings.TrimRight(s, ". ")
	if strings.HasPrefix(s, ".") {
		s = "_" + s[1:]
	}
	if s == "" {
		return "_"
	}
	return s
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	out, _, err := runWith(ctx, nil, name, args...)
	return out, err
}

// runWith returns what the program wrote to each of its two outputs.
func runWith(ctx context.Context, in io.Reader, name string, args ...string) (said, also string, err error) {
	online, most := name == "yt-dlp", child.Offline
	if online {
		most = child.Online
	}
	ctx, stop := context.WithTimeout(ctx, most)
	defer stop()
	cmd := child.Command(ctx, online, name, args...)
	var stderr strings.Builder
	cmd.Stdin, cmd.Stderr = in, &stderr
	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", "", fmt.Errorf("%s took too long", name)
	} else if err != nil {
		if last := upload.Fault(stderr.String()); last != "" {
			return "", "", fmt.Errorf("%s: %s", name, route.Redact(last))
		}
		return "", "", fmt.Errorf("%s: %w", name, err)
	}
	return string(out), stderr.String(), nil
}

func duration(ctx context.Context, file string) (float64, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", file)
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(out), 64)
}

var loudness = regexp.MustCompile(`I:\s+(-?[\d.]+) LUFS`)

// gain is how far the song is from -23 LUFS, the level Opus tags refer to.
func gain(ctx context.Context, file string) (float64, error) {
	_, out, err := runWith(ctx, nil, "ffmpeg", "-nostdin", "-hide_banner", "-i", file, "-map", "0:a:0", "-af", "ebur128=framelog=quiet", "-f", "null", "-")
	if err != nil {
		return 0, err
	}
	all := loudness.FindAllStringSubmatch(out, -1)
	if len(all) == 0 {
		return 0, errors.New("ffmpeg gave no loudness")
	}
	v, err := strconv.ParseFloat(all[len(all)-1][1], 64)
	return -23 - v, err
}

func (g *Getter) save(ctx context.Context, from, to string) error {
	res, err := g.open(ctx, from)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, 10<<20))
	return errors.Join(err, f.Close())
}

func (g *Getter) open(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "hymnarr (https://github.com/Y4JS0N/hymnarr)")
	c := *g.HTTP
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != via[0].URL.Scheme || r.URL.Host != via[0].URL.Host && !pictures(r.URL) || len(via) > 5 {
			return errors.New("sent elsewhere")
		}
		return nil
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, errors.New("not reachable")
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("answered %d", res.StatusCode)
	}
	return res, nil
}

func (g *Getter) lyrics(ctx context.Context, t spotify.Track) (text, kind string, err error) {
	base := g.Lyrics
	if base == "" {
		base = "https://lrclib.net"
	}
	if len(t.Artists) == 0 {
		return "", "none", nil
	}
	q := url.Values{"track_name": {t.Title}, "artist_name": {t.Artists[0]}, "album_name": {t.Album}, "duration": {strconv.Itoa(int(math.Round(t.Seconds)))}}
	res, err := g.open(ctx, base+"/api/get?"+q.Encode())
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			err = nil // most small artists have none
		}
		return "", "none", err
	}
	defer res.Body.Close()
	var l struct {
		Synced string `json:"syncedLyrics"`
		Plain  string `json:"plainLyrics"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&l); err != nil {
		return "", "none", err
	}
	switch {
	case l.Synced != "":
		return l.Synced, "synced", nil
	case l.Plain != "":
		return l.Plain, "plain", nil
	}
	return "", "none", nil
}
