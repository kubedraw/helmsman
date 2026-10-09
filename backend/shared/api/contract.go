package api

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
)

// Specification is the single contract used by every service and both DTO generators.
//
//go:embed openapi.yaml
var Specification []byte

const Prefix = "/api/v1"

var (
	documentOnce sync.Once
	document     *openapi3.T
	documentErr  error
)

// Document returns the immutable, embedded specification.
func Document() (*openapi3.T, error) {
	documentOnce.Do(func() {
		document, documentErr = openapi3.NewLoader().LoadFromData(Specification)
		if documentErr == nil {
			documentErr = document.Validate(context.Background())
		}
	})
	return document, documentErr
}

func ValidateJSON(schemaName string, data []byte) error {
	doc, err := Document()
	if err != nil {
		return err
	}
	schema := doc.Components.Schemas[schemaName]
	if schema == nil {
		return fmt.Errorf("unknown API schema %q", schemaName)
	}
	var value interface{}
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return schema.Value.VisitJSON(value, openapi3.EnableFormatValidation())
}
