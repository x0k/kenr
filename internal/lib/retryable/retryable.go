package retryable

import (
	"context"
	"errors"
	"math"
	"time"
)

type RetryFunc func(ctx context.Context) error

type Retryable struct {
	fn            RetryFunc
	backoffFactor time.Duration
	isFinalError  func(error) bool
	maxAttempts   uint
	timeout       time.Duration
	delay         time.Duration
}

func IsContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func New(
	fn RetryFunc,
) *Retryable {
	return &Retryable{
		fn:            fn,
		backoffFactor: 1,
		isFinalError:  IsContextError,
		maxAttempts:   math.MaxUint,
	}
}

func (r Retryable) Clone() *Retryable {
	return &r
}

func (r *Retryable) WithBackoff(factor time.Duration) *Retryable {
	r.backoffFactor = factor
	return r
}

func (r *Retryable) WithAttempts(attempts uint) *Retryable {
	r.maxAttempts = attempts
	return r
}

func (r *Retryable) WithTimeout(timeout time.Duration) *Retryable {
	r.timeout = timeout
	return r
}

func (r *Retryable) WithDelay(delay time.Duration) *Retryable {
	r.delay = delay
	return r
}

func (r *Retryable) Run(ctx context.Context) error {
	delay := r.delay
	if r.timeout > 0 {
		var cancel func()
		ctx, cancel = context.WithTimeout(ctx, r.timeout)
		defer cancel()
	}
	for attempt := uint(1); attempt < r.maxAttempts; attempt++ {
		if err := r.fn(ctx); err == nil {
			return nil
		} else if r.isFinalError(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay *= r.backoffFactor
	}
	return r.fn(ctx)
}
