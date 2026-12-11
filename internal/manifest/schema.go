package manifest

import (
	"encoding/json"
	"fmt"

	"github.com/invopop/jsonschema"
)

// JSONSchema returns the Draft 2020-12 JSON Schema for carryon v1 manifests.
func JSONSchema() ([]byte, error) {
	r := &jsonschema.Reflector{
		DoNotReference:            true,
		AllowAdditionalProperties: false,
	}
	schema := r.Reflect(&Manifest{})
	schema.ID = "https://carryon.dev/schema/v1/carryon.schema.json"
	schema.Title = "carryon manifest v1"
	schema.Description = "Schema for carryon.yml / carryon.yaml setup manifests."

	out, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal JSON schema: %w", err)
	}
	return append(out, '\n'), nil
}
