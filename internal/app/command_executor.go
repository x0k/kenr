package app

import (
	"context"
	"os"
	"os/exec"
)

type commandExecutor struct {
}

func NewCommandExecutor() *commandExecutor {
	return &commandExecutor{}
}

func (e *commandExecutor) Exec(ctx context.Context, command string) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	return cmd.Run()
}
