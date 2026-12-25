// Package route is the way the helper takes to the internet: straight, or
// through a proxy the owner set. There is no falling back from one to the
// other, since a proxy is often there to hide the owner's address.
package route

import (
	"errors"
	"net/http"
	"net/url"
	"os"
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
		return http.ProxyFromEnvironment(r)
	}
	return &http.Client{Timeout: timeout, Transport: t}
}

// Env is the environment for yt-dlp. The proxy goes in here and not on the
// command line, which everyone on the machine can read.
func Env() []string {
	env := os.Environ()
	u := proxy.Load()
	if u == nil {
		return env
	}
	env = slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(strings.ToLower(kv), "=")
		return strings.HasSuffix(name, "_proxy")
	})
	return append(env, "http_proxy="+u.String(), "https_proxy="+u.String(), "all_proxy="+u.String())
}
