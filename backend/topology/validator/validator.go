package validator

import (
	"github.com/kubedraw/helmsman/backend/shared/api"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"github.com/kubedraw/helmsman/backend/topology/model"
)

type ValidationError = api.FieldError
type ValidationResult = api.ValidateResponse

func Validate(topology *model.Topology) ValidationResult {
	return analysis.Validate(topology)
}

func Analyze(topology *model.Topology) api.AnalyzeResponse {
	return analysis.Analyze(topology)
}
