package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// Only a missing command permits fallback. Never repeat a failed transfer.
func downloader(ctx context.Context, name string, args ...string) *exec.Cmd {
	if os.Getenv("STASH_UNIX_PROXY") == "1" {
		// The container adapter installs the socket restrictions before running the CLI.
		return exec.CommandContext(ctx, "/opt/stash/media-tool", append([]string{name}, args...)...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if errors.Is(cmd.Err, exec.ErrNotFound) {
		module := strings.ReplaceAll(name, "-", "_")
		return exec.CommandContext(ctx, "python3", append([]string{"-I", "-m", module}, args...)...)
	}
	return cmd
}
