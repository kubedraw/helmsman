package logger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestProductionJSONAndStructuredFields(t *testing.T) {
	var output bytes.Buffer
	log := newLogger("production", zapcore.AddSync(&output))
	log.Debug("hidden debug")
	log.Info("job started", zap.String("job_id", "job-123"), zap.Bool("execution_enabled", true))
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["msg"] != "job started" || record["level"] != "info" || record["job_id"] != "job-123" || record["execution_enabled"] != true || record["time"] == nil {
		t.Fatal("production log lost structured fields")
	}
}

func TestDevelopmentConsoleAndGlobalLogger(t *testing.T) {
	var output bytes.Buffer
	newLogger("development", zapcore.AddSync(&output)).Debug("development debug", zap.String("service", "auth"))
	if !strings.Contains(output.String(), "development debug") || !strings.Contains(output.String(), "auth") {
		t.Fatal("development debug log missing")
	}
	before := zap.L()
	t.Cleanup(func() { zap.ReplaceGlobals(before) })
	log := New("production")
	if zap.L() != log {
		t.Fatal("background jobs do not use the configured logger")
	}
}
