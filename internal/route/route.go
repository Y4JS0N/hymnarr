// Package route is the way the helper takes to the internet: straight, or
// through a proxy the owner set. There is no falling back from one to the
// other, since a proxy is often there to hide the owner's address.
package route

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

var proxy atomic.Pointer[url.URL]

// ErrProxy means the address of the proxy cannot be used.
var ErrProxy = errors.New("the proxy address in the settings is not usable; it looks like http://host:8888 or socks5://host:1080")

// Use sends everything through the proxy from now on; empty means straight.
func Use(address string) error {
	if address == "" {
		proxy.Store(nil)
		return nil
	}
	u, err := Check(address)
	if err != nil {
		return err
	}
	proxy.Store(u)
	return nil
}

// Check reads the address of a proxy. The error never holds the address, as
// there may be a password in it.
func Check(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.Port() == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) {
		return nil, ErrProxy
	}
	if u.Scheme == "socks5" {
		u.Scheme = "socks5h" // or yt-dlp would look names up beside the proxy
	}
	return u, nil
}

// Client is for the requests the helper makes itself.
func Client(timeout time.Duration) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true // so no connection outlives a change of the setting
	t.Proxy = func(r *http.Request) (*url.URL, error) {
		if u := proxy.Load(); u != nil {
			return u, nil
		}
		return fromEnv(r)
	}
	return &http.Client{Timeout: timeout, Transport: t}
}

// fromEnv finds the proxy in the environment. Go knows no ALL_PROXY, but yt-dlp
// does, and both must take the same way.
func fromEnv(r *http.Request) (*url.URL, error) {
	u, err := http.ProxyFromEnvironment(r)
	if u != nil || err != nil {
		return u, err
	}
	for _, name := range []string{"ALL_PROXY", "all_proxy"} {
		if v := os.Getenv(name); v != "" {
			return Check(v)
		}
	}
	return nil, nil
}

var login = regexp.MustCompile(`://[^/\s]*@`)

// Redact takes user names and passwords out of addresses in a message, and the
// password of the proxy wherever it is.
func Redact(s string) string {
	s = login.ReplaceAllString(s, "://…@")
	if u := proxy.Load(); u != nil {
		if word, _ := u.User.Password(); word != "" {
			_, coded, _ := strings.Cut(u.User.String(), ":")
			s = strings.NewReplacer(coded, "…", word, "…").Replace(s)
		}
	}
	return s
}

// Env is the environment for other programs. The proxy goes in here and not on
// the command line, which everyone on the machine can read. Programs that stay
// offline get none, and no program gets the Spotify key or what HolyArrs gave the
// plugin, such as its token.
func Env(online bool) []string {
	u := proxy.Load()
	var env []string
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		name = strings.ToLower(name)
		switch isProxy := strings.HasSuffix(name, "_proxy"); {
		case strings.HasPrefix(name, "spotify_"), strings.HasPrefix(name, "holyarrs_"), isProxy && (u != nil || !online):
			continue
		case isProxy && strings.HasPrefix(strings.ToLower(value), "socks5://"): // see Check
			kv = kv[:len(name)+1] + "socks5h://" + value[len("socks5://"):]
		}
		env = append(env, kv)
	}
	if u == nil || !online {
		return env
	}
	return append(env, "http_proxy="+u.String(), "https_proxy="+u.String(), "all_proxy="+u.String())
}
