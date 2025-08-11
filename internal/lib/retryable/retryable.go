package retryable

import (
	"context"
	"time"
)

type retryFunc func(ctx context.Context) error

type predicate func(err error) bool

func and(a predicate, b predicate) predicate {
	return func(err error) bool {
		return a(err) && b(err)
	}
}

type Retryable struct {
	fn            retryFunc
	condition     predicate
	backoffFactor time.Duration
	timeout       time.Duration
	delay         time.Duration
}

func whileError(err error) bool {
	return err != nil
}

func New(
	fn retryFunc,
) *Retryable {
	return &Retryable{
		fn:            fn,
		backoffFactor: 1,
		condition:     whileError,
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
	if attempts > 0 {
		c := uint(0)
		r.and(func(err error) bool {
			c++
			return c < attempts
		})
	}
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
	err := r.fn(ctx)
	for r.condition(err) {
		if delay == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
			delay *= r.backoffFactor
		}
		err = r.fn(ctx)
	}
	return err
}

func (r *Retryable) and(b predicate) {
	r.condition = and(r.condition, b)
}
