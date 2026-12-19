// Command specfix patches known defects in the published Hevy OpenAPI
// document so that oapi-codegen can load it. api/openapi.json itself is never
// modified; this writes a fixed copy that is used only as generator input.
//
// Usage: specfix <in.json> <out.json>
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: specfix <in.json> <out.json>")
		os.Exit(2)
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		fatal(err)
	}
	fix(doc)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(os.Args[2], append(out, '\n'), 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "specfix:", err)
	os.Exit(1)
}

// fix walks the document and applies, in place:
//
//  1. Schema property `required: true` (OpenAPI 2 syntax) is removed and the
//     property name is added to the parent schema's `required` array.
//  2. Schemas with `type: enum` (not a valid type) become `type: string`.
//  3. Parameters with no `schema` get `schema: {type: string}`.
func fix(node any) {
	switch n := node.(type) {
	case map[string]any:
		if props, ok := n["properties"].(map[string]any); ok {
			var req []string
			for name, p := range props {
				pm, ok := p.(map[string]any)
				if !ok {
					continue
				}
				if b, isBool := pm["required"].(bool); isBool {
					delete(pm, "required")
					if b {
						req = append(req, name)
					}
				}
			}
			if len(req) > 0 {
				sort.Strings(req)
				existing, _ := n["required"].([]any)
				for _, r := range req {
					existing = append(existing, r)
				}
				n["required"] = existing
			}
		}
		if n["type"] == "enum" {
			n["type"] = "string"
		}
		if _, hasIn := n["in"]; hasIn {
			if _, hasName := n["name"]; hasName {
				if _, hasSchema := n["schema"]; !hasSchema {
					if _, hasContent := n["content"]; !hasContent {
						n["schema"] = map[string]any{"type": "string"}
					}
				}
			}
		}
		for _, v := range n {
			fix(v)
		}
	case []any:
		for _, v := range n {
			fix(v)
		}
	}
}
