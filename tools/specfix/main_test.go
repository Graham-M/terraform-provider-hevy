package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestFix(t *testing.T) {
	in := `{
	  "paths": {"/x/{id}": {"get": {"parameters": [
	    {"name": "id", "in": "path", "required": true},
	    {"name": "q", "in": "query", "schema": {"type": "integer"}}
	  ]}}},
	  "components": {"schemas": {
	    "Body": {"type": "object", "properties": {
	      "exercise": {"required": true, "type": "object", "properties": {"t": {"type": "string"}}},
	      "other": {"required": false, "type": "string"}
	    }},
	    "E": {"type": "enum", "enum": ["a"]}
	  }}
	}`
	var doc map[string]any
	if err := json.Unmarshal([]byte(in), &doc); err != nil {
		t.Fatal(err)
	}
	fix(doc)
	out, _ := json.Marshal(doc)
	var got map[string]any
	_ = json.Unmarshal(out, &got)

	schemas := got["components"].(map[string]any)["schemas"].(map[string]any)
	body := schemas["Body"].(map[string]any)
	if !reflect.DeepEqual(body["required"], []any{"exercise"}) {
		t.Errorf("Body.required = %v", body["required"])
	}
	for name, p := range body["properties"].(map[string]any) {
		if _, has := p.(map[string]any)["required"]; has {
			t.Errorf("property %s still has a boolean required", name)
		}
	}
	if schemas["E"].(map[string]any)["type"] != "string" {
		t.Errorf("enum type not fixed: %v", schemas["E"])
	}
	params := got["paths"].(map[string]any)["/x/{id}"].(map[string]any)["get"].(map[string]any)["parameters"].([]any)
	if s := params[0].(map[string]any)["schema"]; !reflect.DeepEqual(s, map[string]any{"type": "string"}) {
		t.Errorf("path param schema = %v", s)
	}
	if s := params[1].(map[string]any)["schema"].(map[string]any)["type"]; s != "integer" {
		t.Errorf("existing schema was overwritten: %v", s)
	}
}
