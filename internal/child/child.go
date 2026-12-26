// Package child starts the programs the helper needs, such as yt-dlp and ffmpeg.
package child

import (
	"context"
	"os/exec"
	"syscall"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/route"
)

// How long a program may take before it counts as stuck.
const (
	Online  = 30 * time.Minute // a long mix over a slow line
	Offline = 10 * time.Minute
)

// Online programs get the proxy, others do not learn of it.
func Command(ctx context.Context, online bool, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = route.Env(online)
	// yt-dlp starts programs of its own. They end with it, or one of them would
	// keep the output open and the helper waiting.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	return cmd
}
