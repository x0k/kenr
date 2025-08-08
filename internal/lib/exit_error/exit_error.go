package exit_error

import "errors"

type ExitError struct {
	err  error
	code int
}

func New(
	message string,
	code int,
) *ExitError {
	return &ExitError{errors.New(message), code}
}

func (e *ExitError) Error() string {
	return e.err.Error()
}

func (e *ExitError) ExitCode() int {
	return e.code
}
