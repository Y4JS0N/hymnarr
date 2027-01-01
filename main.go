// The plugin is the page in HolyArrs, and it does the work with the programs it
// carries. Who would rather have a helper beside HolyArrs do it, behind a VPN for
// example, gives the plugin a folder to share with it.
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	programs "github.com/Y4JS0N/hymnarr-programs"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/work"
)

//go:embed web
var web embed.FS

func main() {
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p := &plugin{
		target: strings.TrimSuffix(os.Getenv("HOLYARRS_PLUGIN_TARGET"), "/"),
		token:  os.Getenv("HOLYARRS_PLUGIN_TOKEN"),
		http:   &http.Client{Timeout: 40 * time.Second},
		home: work.Home{
			Data: os.Getenv("HOLYARRS_PLUGIN_DATA"), Music: os.Getenv("HOLYARRS_PLUGIN_FOLDER_MUSIC"), Shared: os.Getenv("HOLYARRS_PLUGIN_FOLDER_DESK"),
			New: os.Getenv("HOLYARRS_PLUGIN_SETTING_NEW_LIBRARY") == "true", Packages: programs.Alpine,
		},
	}
	if p.target == "" || p.token == "" {
		log.Fatal("this program is started by HolyArrs, as a plugin")
	}
	p.settings = settings(os.LookupEnv)
	p.key = spotifyKey()
	go p.hand(ctx)
	var all sync.WaitGroup
	all.Go(func() { p.work(ctx) })
	p.serve(ctx)
	all.Wait()
}

// spotifyKey puts the key of the settings where the work looks for it. The
// helper has its own.
func spotifyKey() bool {
	all := true
	for _, name := range []string{"SPOTIFY_CLIENT_ID", "SPOTIFY_CLIENT_SECRET"} {
		key := strings.TrimSpace(os.Getenv("HOLYARRS_PLUGIN_SETTING_" + name))
		all = all && key != ""
		_ = os.Setenv(name, key)
	}
	return all
}

// work does what a helper would, unless one does. It comes back when ctx ends.
func (p *plugin) work(ctx context.Context) {
	if p.home.Music == "" || p.home.Data == "" {
		return
	}
	for {
		begin, err := p.home.Begin()
		if err == nil && begin {
			// The settings come first, or the work would begin with others.
			if err = os.MkdirAll(p.home.Desk(), 0o755); err == nil {
				err = desk.SaveSettings(p.home.Desk(), p.settings)
			}
		}
		if err != nil {
			if old, _ := p.trouble.Swap(err.Error()).(string); old != err.Error() {
				log.Printf("the work cannot begin: %v", err)
			}
		} else if p.trouble.Store(""); begin {
			break
		}
		if !sleep(ctx, 2*time.Second) {
			return
		}
	}
	p.inside.Store(true)
	work.Inside(ctx, p.home)
}

// folder is where the page and whoever does the work meet, if that is known yet.
func (p *plugin) folder() string {
	if p.inside.Load() {
		return p.home.Desk()
	}
	return p.home.Shared
}

// hand gives the settings to the helper once it can.
func (p *plugin) hand(ctx context.Context) {
	for err := p.save(); err != nil; err = p.save() {
		log.Printf("the settings could not be passed on: %v", err)
		if !sleep(ctx, time.Minute) {
			return
		}
	}
}

// save hands the settings to the helper. While that fails, the helper may go out
// without the proxy the owner set, so the page says so and tries again.
func (p *plugin) save() error {
	if p.folder() == "" {
		return nil
	}
	return desk.SaveSettings(p.folder(), p.settings)
}

// settings reads what the owner set. HolyArrs starts the plugin again after
// every change, so once is enough.
func settings(env func(string) (string, bool)) desk.Settings {
	number := func(key string, fallback int) int {
		text, _ := env("HOLYARRS_PLUGIN_SETTING_" + key)
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return fallback
		}
		return n
	}
	proxy, known := env("HOLYARRS_PLUGIN_SETTING_PROXY")
	if proxy = strings.TrimSpace(proxy); !known {
		// HolyArrs could not open it. The helper refuses this rather than go
		// out without the proxy the owner wanted.
		proxy = "unreadable"
	}
	return desk.Settings{Proxy: proxy, Limit: number("LIMIT", 30), Pause: number("PAUSE", 20), Hours: number("HOURS", 24)}
}

type plugin struct {
	target, token string
	home          work.Home
	key           bool         // there is a key for Spotify in the settings
	inside        atomic.Bool  // the work is done here and not by a helper
	trouble       atomic.Value // why it cannot begin here, as text
	settings      desk.Settings
	http          *http.Client
}

// atOnce is how many files the page can ask for at the same time.
const atOnce = 4

func (p *plugin) serve(ctx context.Context) {
	for wait := time.Second; ; wait = min(2*wait, time.Minute) {
		err := p.declare(ctx)
		if err == nil {
			break
		}
		log.Printf("the page cannot be shown yet: %v", err)
		if !sleep(ctx, wait) {
			return
		}
	}
	var all sync.WaitGroup
	for range atOnce {
		all.Go(func() { p.poll(ctx) })
	}
	all.Wait()
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// declare tells HolyArrs about the page. Older versions refuse the place in
// the sidebar, so they are told without it.
func (p *plugin) declare(ctx context.Context) error {
	page := map[string]any{"id": "hymnarr", "title": "Hymnarr", "file": "index.html",
		"sidebar": map[string]any{"section": "library"}}
	status, _, err := p.call(ctx, "PUT", "pages", []any{page})
	if err == nil && status == http.StatusBadRequest {
		delete(page, "sidebar")
		status, _, err = p.call(ctx, "PUT", "pages", []any{page})
	}
	if err == nil && status >= 300 {
		err = fmt.Errorf("HolyArrs answered %d", status)
	}
	return err
}

func (p *plugin) call(ctx context.Context, method, hook string, body any) (int, []byte, error) {
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.target+"/api/v1/plugin-hooks/"+hook, in)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := p.http.Do(req)
	if err != nil {
		return 0, nil, errors.New("HolyArrs does not answer")
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, out, err
}

// poll waits for files the page asks for, one after the other.
func (p *plugin) poll(ctx context.Context) {
	wait := time.Second
	for ctx.Err() == nil {
		status, b, err := p.call(ctx, "GET", "pages", nil)
		var job struct {
			ID      string `json:"id"`
			Op      string `json:"op"`
			Payload struct {
				Path string `json:"path"`
			} `json:"payload"`
		}
		switch {
		case err == nil && status == http.StatusNoContent:
			wait = time.Second
			continue
		case err != nil || status != http.StatusOK || json.Unmarshal(b, &job) != nil:
			if !sleep(ctx, wait) {
				return
			}
			wait = min(2*wait, time.Minute)
			continue
		}
		wait = time.Second
		answer := map[string]any{"job": job.ID}
		if job.Op == "file" {
			code, body := p.file(job.Payload.Path)
			answer["data"] = map[string]any{"status": code, "body": body}
		} else {
			answer["error"] = "unknown job"
		}
		if _, _, err := p.call(ctx, "POST", "pages", answer); err != nil && ctx.Err() == nil {
			log.Printf("an answer got lost: %v", err)
		}
	}
}

// file gives the page what it asked for. The page can load nothing but scripts
// and pictures, so the status is a script that hands it over, and a note is a
// script whose address holds the note.
func (p *plugin) file(name string) (int, []byte) {
	dir, rest, _ := strings.Cut(name, "/")
	switch dir {
	case "status":
		seen, _, _ := strings.Cut(rest, ".")
		return http.StatusOK, p.status(seen)
	case "note":
		return http.StatusOK, p.note(strings.TrimSuffix(rest, ".js"))
	}
	b, err := fs.ReadFile(web, path.Join("web", name))
	if err != nil {
		return http.StatusNotFound, nil
	}
	return http.StatusOK, b
}

func script(call string, v any) []byte {
	b, err := json.Marshal(v) // also escapes what would end a script
	if err != nil {
		b = []byte("null")
	}
	return []byte(call + "(" + string(b) + ");")
}

var errNoFolder = errors.New("no folder")

func (p *plugin) status(seen string) []byte {
	if t, _ := p.trouble.Load().(string); t != "" {
		return script("page.trouble", t)
	}
	inside, folder := p.inside.Load(), p.folder()
	if folder == "" {
		if p.home.Music != "" {
			return script("page.trouble", "begins")
		}
		return script("page.trouble", errNoFolder.Error())
	}
	if err := p.save(); err != nil {
		log.Printf("the settings could not be passed on: %v", err)
		return script("page.trouble", "unsaved")
	}
	s, err := desk.Read(folder)
	if err != nil {
		log.Printf("cannot read the status: %v", err)
		return script("page.trouble", "unreadable")
	}
	if s.Version != "" && s.Version == seen {
		return script("page.same", map[string]any{"alive": s.Alive, "now": time.Now()})
	}
	return script("page.show", struct {
		desk.Status
		Now    time.Time `json:"now"`    // the browser's clock may be wrong
		Ours   int       `json:"ours"`   // what the helper's Talk should be
		Inside bool      `json:"inside"` // there is no helper, or it is not needed any more
		Move   string    `json:"move,omitempty"`
		Key    bool      `json:"key"`
	}{s, time.Now(), desk.Talk, inside, p.move(&s), p.key})
}

// move says how it stands with taking the work over from the helper.
func (p *plugin) move(s *desk.Status) string {
	switch {
	case p.home.Shared == "" || p.home.Music == "" || s.Version == "":
		return ""
	case p.inside.Load():
		if old, err := desk.Read(p.home.Shared); err == nil && old.Version != "" {
			return "done"
		}
		return ""
	case s.Moved:
		return "now"
	case p.settings.Proxy != "":
		return "proxy"
	case s.Stays:
		return "stays"
	case !s.Moves:
		return "old"
	}
	return "offer"
}

func (p *plugin) note(text string) []byte {
	var n struct {
		ID string `json:"id"`
		playlist.Ask
	}
	b, err := base64.RawURLEncoding.DecodeString(text)
	if err == nil {
		err = json.Unmarshal(b, &n)
	}
	folder := p.folder()
	if err == nil && folder == "" {
		err = errNoFolder
	}
	if err == nil && n.Do == desk.Move && p.move(&desk.Status{Version: "1", Moves: true}) != "offer" {
		err = errors.New("the work cannot move to the plugin now")
	}
	if err == nil {
		err = desk.Leave(folder, n.ID, n.Ask)
	}
	out := map[string]string{"id": n.ID}
	if err != nil {
		log.Printf("a note could not be left: %v", err)
		out["error"] = err.Error()
	}
	return script("page.left", out)
}
