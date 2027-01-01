// Package bundle starts the programs the plugin carries. They are Alpine
// packages, which are unpacked once into the plugin's folder.
package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/scripts"
)

// Kit is the unpacked programs.
type Kit struct {
	root   string
	loader []string // what every program is started with
	env    []string
	held   *os.File // the loader in memory
}

// form goes up when other parts of the packages are unpacked.
const form = "1"

// ErrProcessor means there are no programs for this computer.
var ErrProcessor = errors.New("this plugin has no programs for this processor")

// Open unpacks the packages into a folder of its own in dir, unless that was
// done before, and removes the programs of older versions.
func Open(dir string, packages fs.FS) (*Kit, error) {
	names, err := fs.Glob(packages, "*/*.apk")
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, ErrProcessor
	}
	// The name of a package holds its version, and Alpine never uses one twice.
	sum := sha256.Sum256([]byte(form + strings.Join(names, "\n")))
	root := filepath.Join(dir, fmt.Sprintf("programs-%x", sum[:6]))
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		err = unpackAll(root, packages, names)
		if err != nil {
			return nil, fmt.Errorf("the programs cannot be unpacked: %w", err)
		}
	} else if err != nil {
		return nil, err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "programs-*"))
	for _, at := range old {
		if at != root {
			os.RemoveAll(at)
		}
	}
	return open(root)
}

func unpackAll(root string, packages fs.FS, names []string) error {
	part := root + ".part"
	if err := os.RemoveAll(part); err != nil {
		return err
	}
	defer os.RemoveAll(part)
	for _, name := range names {
		f, err := packages.Open(name)
		if err != nil {
			return err
		}
		err = unpack(part, f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", path.Base(name), err)
		}
	}
	return os.Rename(part, root)
}

var programs = []string{"ffmpeg", "ffprobe", "qjs"}

// wanted leaves out what none of the programs reads.
func wanted(name string) bool {
	switch {
	case strings.HasPrefix(name, "usr/bin/"):
		name = path.Base(name)
		return slices.Contains(programs, name) || strings.HasPrefix(name, "python3")
	case !strings.HasPrefix(name, "lib/") && !strings.HasPrefix(name, "usr/lib/"):
		return false
	}
	return !strings.Contains(name, "/ensurepip/") && !strings.Contains(name, "/idlelib/") && !strings.Contains(name, "/pydoc_data/")
}

// unpack reads one package: a signature, a description and the files, each
// packed on its own and one behind the other.
func unpack(root string, in io.Reader) error {
	z, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if !filepath.IsLocal(name) || !wanted(name) {
			continue
		}
		at := filepath.Join(root, name)
		if h.Typeflag == tar.TypeDir {
			continue // made with the first file in it
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeSymlink:
			err = os.Symlink(h.Linkname, at)
		case tar.TypeLink:
			err = os.Link(filepath.Join(root, path.Clean(h.Linkname)), at)
		case tar.TypeReg:
			err = write(at, t)
		}
		if err != nil {
			return err
		}
	}
}

func write(at string, from io.Reader) error {
	f, err := os.OpenFile(at, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from)
	return errors.Join(err, f.Close())
}

func open(root string) (*Kit, error) {
	k := &Kit{root: root}
	for _, dir := range []string{"tmp", "scripts"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			return nil, err
		}
	}
	all, err := fs.Glob(scripts.Files, "*.py")
	if err != nil {
		return nil, err
	}
	for _, name := range all {
		b, err := scripts.Files.ReadFile(name)
		if err == nil {
			err = library.Replace(filepath.Join(k.Scripts(), name), b)
		}
		if err != nil {
			return nil, err
		}
	}
	found, _ := filepath.Glob(filepath.Join(root, "lib", "ld-musl-*"))
	if len(found) != 1 {
		return nil, errors.New("the loader of the programs is missing")
	}
	loader := found[0]
	if k.held, err = inMemory(loader); err == nil {
		loader = fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), k.held.Fd())
	} // or else its file may do, where HolyArrs cannot lock files
	lib := filepath.Join(root, "usr", "lib")
	k.loader = []string{loader, "--library-path", strings.Join([]string{filepath.Join(root, "lib"), lib, filepath.Join(lib, "pulseaudio")}, ":")}
	// yt-dlp may come from a newer Alpine, with another Python, than the rest.
	modules, _ := filepath.Glob(filepath.Join(lib, "python3.*", "site-packages"))
	k.env = []string{
		"HYMNARR_LOADER=" + strings.Join(k.loader, "\n"), "HYMNARR_PROGRAMS=" + k.bin(""),
		"PYTHONHOME=" + filepath.Join(root, "usr"), "PYTHONPATH=" + strings.Join(modules, ":"),
		"HOME=" + filepath.Join(root, "tmp"), "TMPDIR=" + filepath.Join(root, "tmp"),
		"SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt",
	}
	return k, nil
}

// inMemory copies a program to memory, the one place a plugin may start others
// from. The path of the file works for as long as the plugin runs.
func inMemory(program string) (*os.File, error) {
	b, err := os.ReadFile(program)
	if err != nil {
		return nil, err
	}
	fd, err := unix.MemfdCreate("loader", unix.MFD_CLOEXEC|unix.MFD_EXEC)
	if errors.Is(err, unix.EINVAL) { // before Linux 6.3
		fd, err = unix.MemfdCreate("loader", unix.MFD_CLOEXEC)
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "loader")
	if _, err := io.Copy(f, bytes.NewReader(b)); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (k *Kit) bin(name string) string { return filepath.Join(k.root, "usr", "bin", name) }

// Scripts is the folder package scripts was written to.
func (k *Kit) Scripts() string { return filepath.Join(k.root, "scripts") }

// Start says how to start a program by its name, and what to add to its environment.
func (k *Kit) Start(name string, args []string) (string, []string, []string) {
	if name == "yt-dlp" {
		name = "python3"
		args = append([]string{filepath.Join(k.Scripts(), "run.py"), "--ffmpeg-location", k.bin(""), "--js-runtimes", "quickjs:" + k.bin("qjs")}, args...)
	}
	runtime.KeepAlive(k.held)
	all := append(slices.Clone(k.loader[1:]), k.bin(name))
	return k.loader[0], append(all, args...), k.env
}
