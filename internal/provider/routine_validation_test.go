package provider

import (
	"os"
	"strings"
	"testing"
)

func TestCheckSetTable(t *testing.T) {
	type fields struct{ w, r, d, du, c, rr bool }
	pres := func(b bool) presence {
		if b {
			return present
		}
		return absent
	}
	mk := func(f fields) setPresence {
		return setPresence{weight: pres(f.w), reps: pres(f.r), distance: pres(f.d), duration: pres(f.du), custom: pres(f.c), repRange: pres(f.rr)}
	}
	// For every type: the exact required set is accepted, rep_range stands in
	// for reps, each required field missing is reported, and each field the
	// type does not take is reported.
	all := []string{"weight_kg", "reps", "distance_meters", "duration_seconds", "custom_metric"}
	for typ, rule := range exerciseTypeRules {
		t.Run(typ, func(t *testing.T) {
			set := func(names []string) fields {
				var f fields
				for _, n := range names {
					switch n {
					case "weight_kg":
						f.w = true
					case "reps":
						f.r = true
					case "distance_meters":
						f.d = true
					case "duration_seconds":
						f.du = true
					case "custom_metric":
						f.c = true
					}
				}
				return f
			}
			req := rule.required.names()
			if p, ok := checkSet(typ, mk(set(req))); !ok || len(p) != 0 {
				t.Fatalf("required fields rejected: %v", p)
			}
			if rule.required&fReps != 0 {
				var without []string
				for _, n := range req {
					if n != "reps" {
						without = append(without, n)
					}
				}
				f := set(without)
				f.rr = true
				if p, _ := checkSet(typ, mk(f)); len(p) != 0 {
					t.Errorf("rep_range should replace reps: %v", p)
				}
			}
			for _, miss := range req {
				var rest []string
				for _, n := range req {
					if n != miss {
						rest = append(rest, n)
					}
				}
				p, _ := checkSet(typ, mk(set(rest)))
				if len(p) != 1 || !strings.Contains(p[0], miss+" ") && !strings.Contains(p[0], miss+"(") || !strings.Contains(p[0], "is required") {
					t.Errorf("missing %s: %v", miss, p)
				}
			}
			for _, n := range all {
				if strings.Contains(strings.Join(rule.allowed.names(), ","), n) {
					continue
				}
				p, _ := checkSet(typ, mk(set(append(append([]string{}, req...), n))))
				if len(p) != 1 || !strings.Contains(p[0], n+" is not used") {
					t.Errorf("extra %s: %v", n, p)
				}
			}
			if rule.allowed&fReps == 0 {
				f := set(req)
				f.rr = true
				if p, _ := checkSet(typ, mk(f)); len(p) != 1 || !strings.Contains(p[0], "rep_range is not used") {
					t.Errorf("rep_range: %v", p)
				}
			}
		})
	}
}

func TestCheckSetUnknownValuesAreNotReported(t *testing.T) {
	// weight_reps with reps unknown and a forbidden field unknown: nothing to say yet.
	p, ok := checkSet("weight_reps", setPresence{weight: present, reps: unknownValue, duration: unknownValue, repRange: absent})
	if !ok || len(p) != 0 {
		t.Errorf("got %v", p)
	}
	// An unknown rep_range may turn out to supply the reps.
	if p, _ := checkSet("weight_reps", setPresence{weight: present, repRange: unknownValue}); len(p) != 0 {
		t.Errorf("got %v", p)
	}
}

func TestCheckSetUnknownTypeIsSkipped(t *testing.T) {
	if p, ok := checkSet("mystery_type", setPresence{weight: present}); ok || p != nil {
		t.Errorf("got %v %v", p, ok)
	}
}

func TestExerciseTypeTableMentionsEveryType(t *testing.T) {
	md := exerciseTypeTable()
	for typ := range exerciseTypeRules {
		if !strings.Contains(md, "`"+typ+"`") {
			t.Errorf("%s missing from the docs table", typ)
		}
	}
}

// The generated docs show the table from a template (the schema description
// would end up in the page's front matter), so keep the two in step.
func TestDocsTemplateHasCurrentTypeTable(t *testing.T) {
	b, err := os.ReadFile("../../templates/resources/routine.md.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), strings.TrimSpace(exerciseTypeTable())) {
		t.Error("templates/resources/routine.md.tmpl does not contain the current exercise type table:\n" + exerciseTypeTable())
	}
}
