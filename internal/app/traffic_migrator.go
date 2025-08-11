package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/template"
	"time"

	"github.com/x0k/kenr/internal/lib/exit_error"
	"github.com/x0k/kenr/internal/lib/retryable"
	"github.com/x0k/kenr/internal/lib/x"
)

var (
	ErrInvalidStepPercent             = errors.New("invalid step percent")
	ErrInvalidStepsDefinition         = errors.New("invalid steps definition")
	ErrCheckCommandTemplatingFailure  = errors.New("check command templating failure")
	ErrStartupCheckFailure            = exit_error.New("startup check failure", ExitStartupCheckFailure)
	ErrUpdateCommandTemplatingFailure = errors.New("update command templating failure")
	ErrUpdateCommandExecutionFailure  = exit_error.New("update command execution failure", ExitUpdateCommandExecutionFailure)
	ErrHealthMonitoringFailure        = exit_error.New("health monitoring failure", ExitHealthMonitoringFailure)
	ErrTrafficShiftRollbackFailure    = exit_error.New("traffic shift rollback failure", ExitTrafficShiftRollbackFailure)
)

type StepPercent uint

func NewStepPercent(percent uint) (StepPercent, error) {
	if percent > 100 {
		return StepPercent(0), fmt.Errorf("%w: %d should be less than or equal 100", ErrInvalidStepPercent, percent)
	}
	return StepPercent(percent), nil
}

var zeroPercent = x.Must(NewStepPercent(0))
var hundredPercent = x.Must(NewStepPercent(100))

func (p StepPercent) Uint() uint {
	return uint(p)
}

type MigrationStep struct {
	duration time.Duration
	percent  StepPercent
}

func NewMigrationStep(
	percent StepPercent,
	duration time.Duration,
) MigrationStep {
	return MigrationStep{
		duration: duration,
		percent:  percent,
	}
}

type MigrationSteps []MigrationStep

func NewMigrationsSteps(data map[uint]time.Duration) ([]MigrationStep, error) {
	l := len(data)
	if l == 0 {
		return nil, nil
	}
	steps := make([]MigrationStep, 0, l)
	for k, d := range data {
		p, err := NewStepPercent(k)
		if err != nil {
			return steps, err
		}
		steps = append(steps, NewMigrationStep(p, d))
	}
	slices.SortFunc(steps, func(a MigrationStep, b MigrationStep) int {
		return int(a.percent) - int(b.percent)
	})
	pp := steps[0].percent
	for i := 1; i < l; i++ {
		cp := steps[i].percent
		if pp >= cp {
			return steps, fmt.Errorf("%w: %d is bigger than or equal %d", ErrInvalidStepsDefinition, pp, cp)
		}
		pp = cp
	}
	return steps, nil
}

type CommandExecutor interface {
	Exec(ctx context.Context, command string) error
}

type TrafficMigrator struct {
	commandExecutor CommandExecutor
	checkTemplate   *template.Template
	checkAttempts   uint
	checkDelay      time.Duration
	checkInterval   time.Duration
	checkTimeout    time.Duration
	updTemplate     *template.Template
	updAttempts     uint
	updDelay        time.Duration
	updTimeout      time.Duration
	steps           MigrationSteps
	startTimeout    time.Duration
	// internal
	sBuilder      strings.Builder
	targetPercent StepPercent
}

func NewTrafficMigrator(
	commandExecutor CommandExecutor,
	checkTemplate *template.Template,
	checkAttempts uint,
	checkDelay time.Duration,
	checkInterval time.Duration,
	checkTimeout time.Duration,
	updateTemplate *template.Template,
	updateAttempts uint,
	updateDelay time.Duration,
	updateTimeout time.Duration,
	steps MigrationSteps,
	startTimeout time.Duration,
) *TrafficMigrator {
	return &TrafficMigrator{
		commandExecutor: commandExecutor,
		checkTemplate:   checkTemplate,
		checkAttempts:   checkAttempts,
		checkDelay:      checkDelay,
		checkInterval:   checkInterval,
		checkTimeout:    checkTimeout,
		updTemplate:     updateTemplate,
		updAttempts:     updateAttempts,
		updDelay:        updateDelay,
		updTimeout:      updateTimeout,
		steps:           steps,
		startTimeout:    startTimeout,
	}
}

func (m *TrafficMigrator) Migrate(ctx context.Context) error {
	startupCheckCmd, err := m.renderCheckCmdTemplate(true)
	if err != nil {
		return err
	}
	if err := m.startupCheckCmd(startupCheckCmd).Run(ctx); err != nil {
		return fmt.Errorf("%w: %v", ErrStartupCheckFailure, err)
	}
	healthCheckCmd, err := m.renderCheckCmdTemplate(false)
	if err != nil {
		return err
	}
	isRollbackRequired := false
	for i, step := range m.steps {
		if err = m.trafficSwitch(ctx, step.percent); err != nil {
			if i > 0 {
				isRollbackRequired = true
			}
			break
		}
		if err = m.healthMonitoring(ctx, step.duration, healthCheckCmd); err != nil {
			isRollbackRequired = true
			break
		}
	}
	if err == nil {
		l := len(m.steps)
		if l == 0 || m.steps[l-1].percent < 100 {
			if err = m.trafficSwitch(ctx, hundredPercent); err != nil && l > 0 {
				isRollbackRequired = true
			}
		}
	}
	if err != nil {
		err = fmt.Errorf("migration to %d%%: %w", m.targetPercent, err)
	}
	if isRollbackRequired {
		if err := m.trafficSwitch(ctx, zeroPercent); err != nil {
			return fmt.Errorf("%w: %v", ErrTrafficShiftRollbackFailure, err)
		}
	}
	return err
}

func (m *TrafficMigrator) renderTemplate(t *template.Template, data any, wErr error) (string, error) {
	m.sBuilder.Reset()
	if err := t.Execute(&m.sBuilder, data); err != nil {
		return "", fmt.Errorf("%w: %v", wErr, err)
	}
	return m.sBuilder.String(), nil
}

func (m *TrafficMigrator) renderCheckCmdTemplate(isStartupCheck bool) (string, error) {
	data := map[string]any{
		"isStartupCheck": isStartupCheck,
	}
	return m.renderTemplate(m.checkTemplate, data, ErrCheckCommandTemplatingFailure)
}

func (m *TrafficMigrator) startupCheckCmd(cmd string) *retryable.Retryable {
	return retryable.New(func(ctx context.Context) error {
		if m.checkTimeout > 0 {
			var cancel func()
			ctx, cancel = context.WithTimeout(ctx, m.checkTimeout)
			defer cancel()
		}
		return m.commandExecutor.Exec(ctx, cmd)
	}).
		WithDelay(m.checkDelay).
		WithTimeout(m.startTimeout)
}

func (m *TrafficMigrator) healthCheckCmd(cmd string) *retryable.Retryable {
	return retryable.New(func(ctx context.Context) error {
		if m.checkTimeout > 0 {
			var cancel func()
			ctx, cancel = context.WithTimeout(ctx, m.checkTimeout)
			defer cancel()
		}
		return m.commandExecutor.Exec(ctx, cmd)
	}).
		WithDelay(m.checkDelay).
		WithAttempts(m.checkAttempts)
}

func (m *TrafficMigrator) updateCmd(percent StepPercent) (*retryable.Retryable, error) {
	wn, wo := PercentsToWeights(percent.Uint())
	data := map[string]any{
		"weightNew": wn,
		"weightOld": wo,
	}
	updCmd, err := m.renderTemplate(m.updTemplate, data, ErrUpdateCommandTemplatingFailure)
	if err != nil {
		return nil, err
	}
	return retryable.New(func(ctx context.Context) error {
		if m.updTimeout > 0 {
			var cancel func()
			ctx, cancel = context.WithTimeout(ctx, m.updTimeout)
			defer cancel()
		}
		return m.commandExecutor.Exec(ctx, updCmd)
	}).
		WithAttempts(m.updAttempts).
		WithDelay(m.updDelay), nil
}

func (m *TrafficMigrator) trafficSwitch(
	ctx context.Context,
	percent StepPercent,
) error {
	m.targetPercent = percent
	updCmd, err := m.updateCmd(percent)
	if err != nil {
		return err
	}
	if err := updCmd.Run(ctx); err != nil {
		return fmt.Errorf("%w: %v", ErrUpdateCommandExecutionFailure, err)
	}
	return nil
}

func (m *TrafficMigrator) healthMonitoring(
	ctx context.Context,
	duration time.Duration,
	checkCmd string,
) error {
	deadline := time.Now().Add(duration)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %v", ErrHealthMonitoringFailure, ctx.Err())
		case <-time.After(m.checkInterval):
			if err := m.healthCheckCmd(checkCmd).Run(ctx); err != nil {
				return fmt.Errorf("%w: %v", ErrHealthMonitoringFailure, err)
			}
		}
	}
	return nil
}
