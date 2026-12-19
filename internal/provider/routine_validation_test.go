package provider

import (
	"os"
	"strings"
	"testing"
)

func TestCheckSetTable(t *testing.T) {
	pres := func(b bool) presence {
		if b {
			return present
		}
		return absent
	}
	all := []struct {
		f    setField
		name string
	}{{fWeight, "weight_kg"}, {fReps, "reps"}, {fDistance, "distance_meters"}, {fDuration, "duration_seconds"}, {fCustom, "custom_metric"}}
	mk := func(fields setField, rangeToo bool) setPresence {
		return setPresence{weight: pres(fields&fWeight != 0), reps: pres(fields&fReps != 0), distance: pres(fields&fDistance != 0),
			duration: pres(fields&fDuration != 0), custom: pres(fields&fCustom != 0), repRange: pres(rangeToo)}
	}
	for typ, allowed := range exerciseTypeRules {
		t.Run(typ, func(t *testing.T) {
			// Nothing required: an empty set and any subset of the allowed fields pass.
			if p, ok := checkSet(typ, mk(0, false)); !ok || len(p) != 0 {
				t.Fatalf("empty set rejected: %v", p)
			}
			for _, n := range all {
				if allowed&n.f != 0 {
					if p, _ := checkSet(typ, mk(n.f, false)); len(p) != 0 {
						t.Errorf("only %s rejected: %v", n.name, p)
					}
				}
			}
			if p, _ := checkSet(typ, mk(allowed, false)); len(p) != 0 {
				t.Errorf("all allowed fields rejected: %v", p)
			}
			// Every field the type does not take is reported, alone and with the allowed ones.
			for _, n := range all {
				if allowed&n.f != 0 {
					continue
				}
				for _, with := range []setField{0, allowed} {
					p, _ := checkSet(typ, mk(with|n.f, false))
					if len(p) != 1 || !strings.Contains(p[0], n.name+" is not used") {
						t.Errorf("extra %s (with %v): %v", n.name, with, p)
					}
				}
			}
			if allowed&fReps != 0 {
				// rep_range alone is fine, and so are other allowed fields with it.
				if p, _ := checkSet(typ, mk(0, true)); len(p) != 0 {
					t.Errorf("rep_range alone rejected: %v", p)
				}
				if p, _ := checkSet(typ, mk(allowed&^fReps, true)); len(p) != 0 {
					t.Errorf("rep_range with other fields rejected: %v", p)
				}
				// Not both.
				if p, _ := checkSet(typ, mk(allowed, true)); len(p) != 1 || !strings.Contains(p[0], "cannot both be set") {
					t.Errorf("reps with rep_range: %v", p)
				}
			} else if p, _ := checkSet(typ, mk(0, true)); len(p) != 1 || !strings.Contains(p[0], "rep_range is not used") {
				t.Errorf("rep_range: %v", p)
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
	// Unknown reps or rep_range next to the other one is not reported either.
	if p, _ := checkSet("weight_reps", setPresence{reps: present, repRange: unknownValue}); len(p) != 0 {
		t.Errorf("got %v", p)
	}
	if p, _ := checkSet("weight_reps", setPresence{reps: unknownValue, repRange: present}); len(p) != 0 {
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
