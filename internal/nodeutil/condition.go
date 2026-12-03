package nodeutil

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/grmrgecko/karakuri/pkg/nodeapi"
)

// ConditionOutcome describes how observation finished.
type ConditionOutcome string

const (
	ConditionMatched   ConditionOutcome = "matched"
	ConditionUnmatched ConditionOutcome = "unmatched"
	ConditionTimeout   ConditionOutcome = "timeout"
)

// WaitCondition checks observations until they remain matched for stableFor or
// timeout elapses. Stability describes samples; changes between polls are unseen.
func WaitCondition(ctx context.Context, ec nodeapi.ExecContext, timeout, interval, stableFor time.Duration, observe func(context.Context) (any, bool, error)) (any, bool, error) {
	last, outcome, err := ObserveCondition(ctx, ec, timeout, interval, stableFor, nil, false, observe)
	return last, outcome == ConditionMatched, err
}

// ObserveCondition observes periodically or on a signal and can exit on the
// first false result. Repeated pending signals may coalesce.
func ObserveCondition(ctx context.Context, ec nodeapi.ExecContext, timeout, interval, stableFor time.Duration, signal <-chan struct{}, exitOnFalse bool, observe func(context.Context) (any, bool, error)) (any, ConditionOutcome, error) {
	if timeout <= 0 || interval <= 0 || stableFor < 0 {
		return nil, "", fmt.Errorf("condition wait needs a positive timeout and poll interval and a nonnegative hold")
	}
	observationCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline := ec.Clock().Now().Add(timeout)
	var since time.Time
	var last any
	for {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		now := ec.Clock().Now()
		if now.After(deadline) {
			return last, ConditionTimeout, nil
		}
		value, matched, err := observe(observationCtx)
		if err != nil {
			if ctx.Err() != nil {
				return nil, "", ctx.Err()
			}
			if errors.Is(observationCtx.Err(), context.DeadlineExceeded) {
				return last, ConditionTimeout, nil
			}
			return nil, "", err
		}
		last = value
		now = ec.Clock().Now()
		if matched {
			if since.IsZero() {
				since = now
			}
			if !now.After(deadline) && now.Sub(since) >= stableFor {
				return last, ConditionMatched, nil
			}
		} else {
			if exitOnFalse && !now.After(deadline) {
				return last, ConditionUnmatched, nil
			}
			since = time.Time{}
		}
		if !now.Before(deadline) {
			return last, ConditionTimeout, nil
		}
		wait := interval
		if left := deadline.Sub(now); left < wait {
			wait = left
		}
		if !since.IsZero() {
			if left := since.Add(stableFor).Sub(now); left > 0 && left < wait {
				wait = left
			}
		}
		var parkErr error
		if parker, ok := ec.(nodeapi.SignalParker); ok && signal != nil {
			parkErr = parker.ParkUntil(ctx, wait, signal)
		} else {
			parkErr = ec.Park(ctx, wait)
		}
		if parkErr != nil {
			return nil, "", parkErr
		}
	}
}
