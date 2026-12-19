package app

import (
	"context"
	"os"
	"os/exec"
)

func downloader(ctx context.Context, name string, args ...string) *exec.Cmd {
	if os.Getenv("STASH_UNIX_PROXY") == "1" {
		return exec.CommandContext(ctx, "/opt/stash/guard", append([]string{name}, args...)...)
	}
	return exec.CommandContext(ctx, name, args...)
}
