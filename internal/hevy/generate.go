package hevy

// The published OpenAPI document has a few defects that stop oapi-codegen from
// loading it (see tools/specfix). api/openapi.json is left untouched; a patched
// copy is generated, used, and removed.
//
//go:generate go run ../../tools/specfix ../../api/openapi.json openapi.fixed.json
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -config oapi-codegen.yaml openapi.fixed.json
//go:generate rm -f openapi.fixed.json
