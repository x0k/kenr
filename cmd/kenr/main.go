package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"text/template"
	"time"

	"github.com/alecthomas/kong"
	"github.com/x0k/kenr/internal/app"
)

var (
	version = "0.0.0"
)

type Globals struct {
	Version kong.VersionFlag `short:"v" help:"Print version information and quit"`
}

type MigrateTrafficCmd struct {
	Check struct {
		Cmd      string        `required:""`
		Attempts uint          `default:"3"`
		Delay    time.Duration `default:"1s"`
		Interval time.Duration `default:"5s"`
		Timeout  time.Duration `default:"10s"`
	} `embed:"" prefix:"check."`
	Update struct {
		Cmd      string                 `required:""`
		Attempts uint                   `default:"3"`
		Delay    time.Duration          `default:"1s"`
		Timeout  time.Duration          `default:"10s"`
		Steps    map[uint]time.Duration ``
	} `embed:"" prefix:"upd."`
	StartTimeout time.Duration `default:"1m"`
}

func (c *MigrateTrafficCmd) Run(ctx context.Context) error {
	steps, err := app.NewMigrationsSteps(c.Update.Steps)
	if err != nil {
		return err
	}
	checkTemplate, err := template.New("checkCmd").Parse(c.Check.Cmd)
	if err != nil {
		return err
	}
	updateTemplate, err := template.New("updCmd").Parse(c.Update.Cmd)
	if err != nil {
		return err
	}
	executor := app.NewCommandExecutor()
	migrator := app.NewTrafficMigrator(
		executor,
		checkTemplate,
		c.Check.Attempts,
		c.Check.Delay,
		c.Check.Interval,
		c.Check.Timeout,
		updateTemplate,
		c.Update.Attempts,
		c.Update.Delay,
		c.Update.Timeout,
		steps,
		c.StartTimeout,
	)
	return migrator.Migrate(ctx)
}

type CLI struct {
	Globals
	MigrateTrafficCmd
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		cancel()
	}()

	cli := CLI{}
	kCtx := kong.Parse(
		&cli,
		kong.Name("kenr"),
		kong.Description("A simple utility for canary deployments"),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact: true,
		}),
		kong.Vars{
			"version": version,
		},
	)
	err := kCtx.Run(ctx)
	kCtx.FatalIfErrorf(err)
}
