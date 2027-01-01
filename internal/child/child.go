// Package child starts the programs Hymnarr needs, such as yt-dlp and ffmpeg.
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

// Start says how to start the programs the plugin carries. It is nil in the
// helper, whose image has them on the PATH.
var Start func(name string, args []string) (path string, all, env []string)

// Online programs get the proxy, others do not learn of it.
func Command(ctx context.Context, online bool, name string, args ...string) *exec.Cmd {
	env := route.Env(online)
	if Start != nil {
		var more []string
		name, args, more = Start(name, args)
		env = append(env, more...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	// yt-dlp starts programs of its own. They end with it, or one of them would
	// keep the output open and Hymnarr waiting.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	return cmd
}
