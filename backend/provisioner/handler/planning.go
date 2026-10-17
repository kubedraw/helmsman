package handler

import (
	"context"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
)

func PlanningProcessor(store *jobs.Store) jobs.Processor {
	return func(ctx context.Context, c *jobs.Claimed, emit func(string, string, string, string) error) (string, error) {
		processor := SimulationProcessor(store)
		code, e := processor(ctx, c, emit)
		if e != nil || c.Job.Mode == "simulation" {
			return code, e
		}
		result, e := store.SavedResult(ctx, c)
		if e != nil {
			return "plan_unavailable", e
		}
		if e = store.SaveTasks(ctx, c, result.Bundle.Steps); e != nil {
			return "task_storage_failed", e
		}
		if e = store.Handoff(ctx, c); e != nil {
			return "handoff_failed", e
		}
		return "planned", jobs.ErrHandedOff
	}
}
