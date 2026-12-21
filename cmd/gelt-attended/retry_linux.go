package main

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"time"

	"gelt/pkg/broker"
)

const operationLimit = 50 * time.Second

// Retry a complete public observation, never splice pages across attempts.
// The parent covers the slot and both lifetime clocks. Each operation gets
// its own budget, including waits and all pages.
func observe[T any](ctx context.Context, logger *slog.Logger, stage string, paged bool, guard broker.CryptoShadowGuard, read func(context.Context, broker.CryptoShadowGuard) (T, error)) (T, error) {
	op, stop := context.WithTimeout(ctx, operationLimit)
	defer stop()
	var zero T
	for attempt := 1; ; attempt++ {
		if op.Err() != nil {
			return zero, op.Err()
		}
		child, cancel := context.WithTimeout(op, broker.ObserverAttempt)
		sent := false
		g := guard
		g.Check = func() error {
			if child.Err() != nil || (sent && !paged) {
				return errClosed
			}
			if err := guard.Check(); err != nil {
				return err
			}
			sent = true
			return nil
		}
		result, err := read(child, g)
		expired := child.Err()
		cancel()
		if err == nil && sent && expired == nil {
			return result, nil
		}
		var fault *broker.ObserverFault
		if !errors.As(err, &fault) {
			fault = &broker.ObserverFault{Class: "invalid"}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(expired, context.DeadlineExceeded) {
				fault = &broker.ObserverFault{Class: "timeout", Retry: true}
			}
		}
		if logger != nil {
			attrs := []any{"stage", stage, "attempt", attempt, "class", fault.Class}
			if fault.Status != 0 {
				attrs = append(attrs, "status", fault.Status, "excerpt", fault.Excerpt)
			}
			logger.Warn("observer read failed", attrs...)
		}
		if !sent || !fault.Retry || attempt >= 3 {
			return zero, fault
		}
		var jitter [1]byte
		rand.Read(jitter[:])
		delay := max(fault.RetryAfter, (time.Second<<(attempt-1))+time.Duration(jitter[0])*time.Millisecond)
		deadline, _ := op.Deadline()
		if delay >= time.Until(deadline) {
			return zero, fault
		}
		select {
		case <-op.Done():
			return zero, op.Err()
		case <-time.After(delay):
		}
	}
}
