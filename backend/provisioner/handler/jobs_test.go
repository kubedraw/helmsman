package handler

import (
	"context"
	"encoding/json"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"os"
	"strings"
	"testing"
)

func TestSimulationVerifiesPlanWithoutClaimingHostSuccess(t *testing.T) {
	raw, err := os.ReadFile("../../shared/topology/testdata/single.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Topology api.Topology `json:"topology"`
	}
	// Test fixtures can be bare graphs or wrapped requests.
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Topology.Nodes == nil {
		if err = json.Unmarshal(raw, &doc.Topology); err != nil {
			t.Fatal(err)
		}
	}
	graph, _ := json.Marshal(doc.Topology)
	events := 0
	code, err := Simulate(context.Background(), &jobs.Claimed{Job: api.Job{Topology: graph}}, func(kind, message, step, status string) error {
		events++
		if status == "succeeded" || status == "ready" {
			t.Fatal("simulation reported a ready host")
		}
		if kind == "step" && (!strings.Contains(message, "not executed") || status != "verified") {
			t.Fatal(message, status)
		}
		return nil
	})
	if err != nil || code != "plan_verified" || events < 3 {
		t.Fatal(code, err, events)
	}
}
func TestSimulationInvalidGraphAndCancellation(t *testing.T) {
	code, err := Simulate(context.Background(), &jobs.Claimed{Job: api.Job{Topology: []byte("{\"nodes\":[],\"edges\":[]}")}}, func(string, string, string, string) error { return nil })
	if err == nil || code != "invalid_topology" {
		t.Fatal(code, err)
	}
	raw, e := os.ReadFile("../../shared/topology/testdata/single.json")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Simulate(ctx, &jobs.Claimed{Job: api.Job{Topology: raw}}, func(string, string, string, string) error { return nil })
	if err == nil {
		t.Fatal("cancelled simulation succeeded")
	}
}
