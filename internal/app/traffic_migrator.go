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
)

var (
	ErrInvalidStepPercent             = errors.New("invalid step percent")
	ErrInvalidStepsDefinition         = errors.New("invalid steps definition")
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
	if percent < 1 || percent > 100 {
		return StepPercent(0), fmt.Errorf("%w: %d should be greater than 0 and less than or equal 100", ErrInvalidStepPercent, percent)
	}
	return StepPercent(percent), nil
}

type MigrationStep struct {
	Percent  StepPercent
	Duration time.Duration
}

func NewMigrationStep(
	percent StepPercent,
	duration time.Duration,
) MigrationStep {
	return MigrationStep{percent, duration}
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
		return int(a.Percent) - int(b.Percent)
	})
	pp := steps[0].Percent
	for i := 1; i < l; i++ {
		cp := steps[i].Percent
		if pp >= cp {
			return steps, fmt.Errorf("%w: %d is bigger than or equal %d", ErrInvalidStepsDefinition, pp, cp)
		}
		pp = cp
	}
	return steps, nil
}

type trafficMigrator struct {
	commandExecutor CommandExecutor
	healthCheck     *retryable.Retryable
	checkAttempts   uint
	checkInterval   time.Duration
	updCmdTemplate  *template.Template
	updCmdAttempts  uint
	updCmdDelay     time.Duration
	steps           MigrationSteps
	startTimeout    time.Duration
	sBuilder        strings.Builder
}

func NewTrafficMigrator(
	commandExecutor CommandExecutor,
	checkCommand string,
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
		healthCheck: retryable.New(func(ctx context.Context) error {
			return commandExecutor.Exec(ctx, checkCommand)
		}).WithDelay(checkDelay),
		checkAttempts:  checkCommandAttempts,
		checkInterval:  checkInterval,
		updCmdTemplate: updateCommandTemplate,
		updCmdAttempts: updateCommandAttempts,
		updCmdDelay:    updateCommandDelay,
		steps:          steps,
		startTimeout:   startTimeout,
	}
}

func (m *trafficMigrator) Migrate(ctx context.Context) error {
	if err := m.healthCheck.
		Clone().
		WithTimeout(m.startTimeout).
		Run(ctx); err != nil {
		return fmt.Errorf("%w: %v", ErrStartupCheckFailure, err)
	}
	var err error
	isRollbackRequired := false
	for i, step := range m.steps {
		if err = m.update(ctx, step.Percent, step.Duration); err != nil {
			if i > 0 || isHealthMonitoringError(err) {
				isRollbackRequired = true
			}
			break
		}
	}
	if err == nil {
		l := len(m.steps)
		if l == 0 || m.steps[l-1].Percent < 100 {
			if err = m.update(ctx, 100, 0); err != nil && isHealthMonitoringError(err) {
				isRollbackRequired = true
			}
		}
	}
	if isRollbackRequired {
		if err = m.update(ctx, 0, 0); err != nil {
			return fmt.Errorf("%w: %v", ErrTrafficShiftRollbackFailure, err)
		}
	}
	return err
}

func (m *trafficMigrator) update(
	ctx context.Context,
	percent StepPercent,
	duration time.Duration,
) error {
	if err := m._update(ctx, percent, duration); err != nil {
		return fmt.Errorf("migration to %d%%: %w", percent, err)
	}
	return nil
}

func (m *trafficMigrator) _update(
	ctx context.Context,
	percent StepPercent,
	duration time.Duration,
) error {
	data := map[string]string{}
	m.sBuilder.Reset()
	if err := m.updCmdTemplate.Execute(&m.sBuilder, data); err != nil {
		return fmt.Errorf("%w: %v", ErrUpdateCommandTemplatingFailure, err)
	}
	updCmd := m.sBuilder.String()
	if err := retryable.New(func(ctx context.Context) error {
		return m.commandExecutor.Exec(ctx, updCmd)
	}).
		WithAttempts(m.updCmdAttempts).
		WithDelay(m.updCmdDelay).
		Run(ctx); err != nil {
		return fmt.Errorf("%w: %v", ErrUpdateCommandExecutionFailure, err)
	}
	deadline := time.Now().Add(duration)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %v", ErrHealthMonitoringFailure, ctx.Err())
		case <-time.After(m.checkInterval):
			if err := m.healthCheck.
				Clone().
				WithAttempts(m.checkAttempts).
				Run(ctx); err != nil {
				return fmt.Errorf("%w: %v", ErrHealthMonitoringFailure, err)
			}
		}
	}
	return nil
}

func isHealthMonitoringError(err error) bool {
	return errors.Is(err, ErrHealthMonitoringFailure)
}
