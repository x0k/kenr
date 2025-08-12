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
		Cmd      string        `required:"" help:"${check_cmd_help}"`
		Attempts uint          `default:"3" help:"Number of retries (does not apply to startup checks)"`
		Delay    time.Duration `default:"1s" help:"Delay before repeating the command when an error occurs"`
		Interval time.Duration `default:"5s" help:"Delay between command calls during health checks"`
		Timeout  time.Duration `default:"10s" help:"Command execution timeout"`
	} `embed:"" prefix:"check."`
	Update struct {
		Cmd      string                 `required:"" help:"${upd_cmd_help}"`
		Attempts uint                   `default:"3" help:"Number of retries"`
		Delay    time.Duration          `default:"1s" help:"Delay before repeating the command when an error occurs"`
		Timeout  time.Duration          `default:"10s" help:"Command execution timeout"`
		Steps    map[uint]time.Duration `help:"${upd_steps_help}"`
	} `embed:"" prefix:"upd."`
	StartupTimeout time.Duration `default:"1m" help:"The time it takes for your application to start up and process the startup check"`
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
		c.StartupTimeout,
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
		kong.Vars{
			"version": version,
			"check_cmd_help": `A Go template for a command that is executed to determine the status of your application.
	The command is invoked in two cases:
	- Startup check: your application is running and ready to accept requests;
	- Health check: your application can handle the load after traffic switching.
	
	You can distinguish between these cases using the variable '.isStartupCheck'.`,
			"upd_cmd_help": `A Go template for a command that is called to switch traffic.
  You should use the '.weightNew' and '.weightOld' variables when switching traffic if you have specified switching steps.`,
			"upd_steps_help": `Switching steps in the format 'percentage=duration;...' where:
	- percentage: an integer from 0 to 100 that determines the percentage of traffic that should go to your application at this step;
	- duration: the time during which the status of your application will be monitored for the specified amount of traffic.`,
		},
	)
	err := kCtx.Run(ctx)
	kCtx.FatalIfErrorf(err)
}
