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

type CommandExecutor interface {
	Exec(ctx context.Context, command string) error
}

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

type trafficMigrator struct {
	commandExecutor  CommandExecutor
	checkCmdTemplate *template.Template
	checkAttempts    uint
	checkDelay       time.Duration
	checkInterval    time.Duration
	updCmdTemplate   *template.Template
	updCmdAttempts   uint
	updCmdDelay      time.Duration
	steps            MigrationSteps
	startTimeout     time.Duration
	// internal
	sBuilder      strings.Builder
	targetPercent StepPercent
}

func NewTrafficMigrator(
	commandExecutor CommandExecutor,
	checkCommandTemplate *template.Template,
	checkCommandAttempts uint,
	checkDelay time.Duration,
	checkInterval time.Duration,
	updateCommandTemplate *template.Template,
	updateCommandAttempts uint,
	updateCommandDelay time.Duration,
	steps MigrationSteps,
	startTimeout time.Duration,
) *trafficMigrator {
	return &trafficMigrator{
		commandExecutor: commandExecutor,
		checkAttempts:   checkCommandAttempts,
		checkDelay:      checkDelay,
		checkInterval:   checkInterval,
		updCmdTemplate:  updateCommandTemplate,
		updCmdAttempts:  updateCommandAttempts,
		updCmdDelay:     updateCommandDelay,
		steps:           steps,
		startTimeout:    startTimeout,
	}
}

func (m *trafficMigrator) Migrate(ctx context.Context) error {
	checkCmd, err := m.checkCmd(true)
	if err != nil {
		return err
	}
	if err := checkCmd.Run(ctx); err != nil {
		return fmt.Errorf("%w: %v", ErrStartupCheckFailure, err)
	}
	checkCmd, err = m.checkCmd(false)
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
		if err = m.healthMonitoring(ctx, step.duration, checkCmd); err != nil {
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

func (m *trafficMigrator) template(t *template.Template, data any, wErr error) (string, error) {
	m.sBuilder.Reset()
	if err := t.Execute(&m.sBuilder, data); err != nil {
		return "", fmt.Errorf("%w: %v", wErr, err)
	}
	return m.sBuilder.String(), nil
}

func (m *trafficMigrator) checkCmd(isStartupCheck bool) (*retryable.Retryable, error) {
	data := map[string]any{
		"isStartupCheck": isStartupCheck,
	}
	checkCmd, err := m.template(m.checkCmdTemplate, data, ErrCheckCommandTemplatingFailure)
	if err != nil {
		return nil, err
	}
	r := retryable.New(func(ctx context.Context) error {
		return m.commandExecutor.Exec(ctx, checkCmd)
	}).
		WithDelay(m.checkDelay)
	if isStartupCheck {
		return r.WithTimeout(m.startTimeout), nil
	}
	return r.WithAttempts(m.checkAttempts), nil
}

func (m *trafficMigrator) updateCmd(percent StepPercent) (*retryable.Retryable, error) {
	wn, wo := percentsToWeights(percent.Uint())
	data := map[string]any{
		"weightNew": wn,
		"weightOld": wo,
	}
	updCmd, err := m.template(m.updCmdTemplate, data, ErrUpdateCommandTemplatingFailure)
	if err != nil {
		return nil, err
	}
	return retryable.New(func(ctx context.Context) error {
		return m.commandExecutor.Exec(ctx, updCmd)
	}).
		WithAttempts(m.updCmdAttempts).
		WithDelay(m.updCmdDelay), nil
}

func (m *trafficMigrator) trafficSwitch(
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

func (m *trafficMigrator) healthMonitoring(
	ctx context.Context,
	duration time.Duration,
	checkCmd *retryable.Retryable,
) error {
	deadline := time.Now().Add(duration)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %v", ErrHealthMonitoringFailure, ctx.Err())
		case <-time.After(m.checkInterval):
			if err := checkCmd.Run(ctx); err != nil {
				return fmt.Errorf("%w: %v", ErrHealthMonitoringFailure, err)
			}
		}
	}
	return nil
}
