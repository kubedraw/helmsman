package jobs

import (
	"context"
	"errors"
	"go.uber.org/zap"
	"sync"
	"time"
)

type Processor func(context.Context, *Claimed, func(string, string, string, string) error) (string, error)

// Run owns at most one job. The processor must honor context cancellation.
func (s *Store) Run(ctx context.Context, mode string, process Processor) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := s.Recover(ctx); err != nil {
			zap.L().Error("Recover jobs", zap.Error(err))
		}
		c, err := s.Claim(ctx, mode)
		if err != nil {
			zap.L().Error("Claim job", zap.Error(err))
		}
		if c != nil {
			s.runClaim(ctx, c, process)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *Store) runClaim(parent context.Context, c *Claimed, process Processor) {
	ctx, cancel := context.WithTimeout(parent, c.Timeout)
	defer cancel()
	heartbeatDone := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-heartbeatDone:
				return
			case <-tick.C:
				beatCtx, beatCancel := context.WithTimeout(context.Background(), 5*time.Second)
				requested, err := s.Heartbeat(beatCtx, c)
				beatCancel()
				if err != nil || requested {
					cancel()
				}
			}
		}
	}()
	code, err := process(ctx, c, func(kind, message, step, status string) error { return s.Emit(ctx, c, kind, message, step, status) })
	cause := ctx.Err()
	cancel()
	close(heartbeatDone)
	wg.Wait()
	if errors.Is(err, ErrHandedOff) {
		return
	}
	status, message := "succeeded", ""
	if err != nil {
		status = "failed"
		message = "Job processing failed"
	}
	if cause == context.DeadlineExceeded {
		status = "failed"
		code = "timeout"
		message = "Job deadline exceeded"
	}
	if cause == context.Canceled {
		status = "interrupted"
		code = "worker_stopped"
		message = "Worker stopped before completion"
	}
	if parent.Err() != nil {
		status = "interrupted"
		code = "shutdown"
		message = "Worker shut down; verify hosts before retrying"
	}
	if errors.Is(err, ErrCancelled) && parent.Err() == nil {
		status = "cancelled"
		if cause == context.DeadlineExceeded {
			status = "failed"
			code = "timeout_terminated"
		}
	}
	if errors.Is(err, ErrInterrupted) {
		status = "interrupted"
	}
	if errors.Is(err, ErrLeaseLost) {
		return
	}
	end, endCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer endCancel()
	if e := s.Finish(end, c, status, code, message); e != nil {
		zap.L().Error("Finish job", zap.String("job_id", c.Job.ID), zap.Error(e))
	}
}
