package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"text/template"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/x0k/kenr/internal/app"
)

type execCall struct {
	cmd string
	ret any
}

func applyExecCalls(e *MockCommandExecutor, calls []execCall) *mock.Call {
	l := len(calls)
	if l > 0 {
		f := e.On("Exec", mock.Anything, calls[0].cmd).Return(calls[0].ret).Once()
		for i := 1; i < l; i++ {
			f = f.On("Exec", mock.Anything, calls[i].cmd).Return(calls[i].ret).Once()
		}
		return f
	}
	return nil
}

func newTemplate(t *testing.T, str string) *template.Template {
	templ, err := template.New("template").Parse(str)
	if err != nil {
		t.Fatalf("failed to compile template: %v", err)
	}
	return templ
}

type opts struct {
	checkTemplate string
	checkAttempts uint
	checkDelay    time.Duration
	checkInterval time.Duration
	checkTimeout  time.Duration
	updTemplate   string
	updAttempts   uint
	updDelay      time.Duration
	updTimeout    time.Duration
	steps         map[uint]time.Duration
	startTimeout  time.Duration
	//
	execCalls []execCall
	execSetup func(e *MockCommandExecutor, c *mock.Call)
}

func setupTrafficMigrator(t *testing.T, o opts) *app.TrafficMigrator {
	e := NewMockCommandExecutor(t)
	c := applyExecCalls(e, o.execCalls)
	if o.execSetup != nil {
		o.execSetup(e, c)
	}
	if o.checkTemplate == "" {
		o.checkTemplate = "check"
	}
	if o.updTemplate == "" {
		o.updTemplate = "upd"
	}
	steps, err := app.NewMigrationsSteps(o.steps)
	if err != nil {
		t.Fatalf("failed to create migration steps: %v", err)
	}
	return app.NewTrafficMigrator(
		e,
		newTemplate(t, o.checkTemplate),
		o.checkAttempts,
		o.checkDelay,
		o.checkInterval,
		o.checkTimeout,
		newTemplate(t, o.updTemplate),
		o.updAttempts,
		o.updDelay,
		o.updTimeout,
		steps,
		o.startTimeout,
	)
}

func newSleep(d time.Duration) func(context.Context, string) error {
	return func(ctx context.Context, _ string) error {
		time.Sleep(d)
		return ctx.Err()
	}
}

func TestTrafficMigratorMigrate(t *testing.T) {
	var err = errors.New("test error")
	_ = err
	cases := []struct {
		name     string
		migrator *app.TrafficMigrator
		err      error
	}{
		{
			name: "happy path",
			migrator: setupTrafficMigrator(t, opts{
				execCalls: []execCall{
					{"check", nil},
					{"upd", nil},
				},
			}),
		},
		{
			name: "happy path with health checks",
			migrator: setupTrafficMigrator(t, opts{
				steps: map[uint]time.Duration{
					100: time.Nanosecond * 5,
				},
				checkInterval: time.Nanosecond,
				execCalls: []execCall{
					{"check", nil},
					{"upd", nil},
					{"check", newSleep(time.Nanosecond)},
					// - Delay 1
					{"check", newSleep(time.Nanosecond)},
					// - Delay 1
					{"check", nil},
				},
			}),
		},
		{
			name: "fail on startup check",
			migrator: setupTrafficMigrator(t, opts{
				startTimeout: 4,
				checkDelay:   time.Nanosecond,
				checkTimeout: time.Nanosecond,
				execCalls: []execCall{
					// Check timeout
					{"check", newSleep(time.Nanosecond * 2)},
					// - Delay 1
					{"check", err},
					// - Delay 1
					{"check", err},
				},
			}),
			err: app.ErrStartupCheckFailure,
		},
		{
			name: "fail on first traffic shift",
			migrator: setupTrafficMigrator(t, opts{
				updAttempts: 2,
				updTimeout:  time.Nanosecond,
				execCalls: []execCall{
					{"check", nil},
					{"upd", newSleep(time.Nanosecond * 2)},
					{"upd", err},
				},
			}),
			err: app.ErrUpdateCommandExecutionFailure,
		},
		{
			name: "fail on health checks",
			migrator: setupTrafficMigrator(t, opts{
				steps: map[uint]time.Duration{
					100: time.Hour,
				},
				checkAttempts: 2,
				checkTimeout:  time.Nanosecond,
				execCalls: []execCall{
					{"check", nil},
					{"upd", nil},
					{"check", newSleep(time.Nanosecond * 2)},
					{"check", err},
					{"upd", nil},
				},
			}),
			err: app.ErrHealthMonitoringFailure,
		},
		{
			name: "fail on second traffic shift",
			migrator: setupTrafficMigrator(t, opts{
				steps: map[uint]time.Duration{
					50: 0,
				},
				updAttempts: 2,
				updTimeout:  time.Nanosecond,
				execCalls: []execCall{
					{"check", nil},
					{"upd", nil},
					// check is skipped
					{"upd", newSleep(time.Nanosecond * 2)},
					{"upd", err},
					// Rollback
					{"upd", nil},
				},
			}),
			err: app.ErrUpdateCommandExecutionFailure,
		},
		{
			name: "fail on second traffic shift and rollback",
			migrator: setupTrafficMigrator(t, opts{
				steps: map[uint]time.Duration{
					50: 0,
				},
				updAttempts: 2,
				updTimeout:  time.Nanosecond,
				execCalls: []execCall{
					{"check", nil},
					{"upd", nil},
					// check is skipped
					{"upd", newSleep(time.Nanosecond * 2)},
					{"upd", err},
					// Rollback
					{"upd", newSleep(time.Nanosecond * 2)},
					{"upd", err},
				},
			}),
			err: app.ErrTrafficShiftRollbackFailure,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var err error
			synctest.Run(func() {
				err = c.migrator.Migrate(t.Context())
			})
			if err != nil {
				if c.err != nil {
					if !strings.Contains(err.Error(), c.err.Error()) {
						t.Fatalf("unexpected error: %v, expected: %v", err, c.err)
					}
				} else {
					t.Fatalf("unexpected error: %v, expected: no error", err)
				}
			} else if c.err != nil {
				t.Fatalf("expected error: %v, but got nothing", c.err)
			}
		})
	}
}
