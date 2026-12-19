package provider

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
)

// Plan-time validation of routine sets against the exercise template's type.
//
// Neither the OpenAPI document nor the Hevy docs say which set fields an
// exercise type takes (the document only lists the type names), so this
// table is written by hand from how the Hevy app logs each type. It is the
// single place to change if Hevy disagrees: the resource documentation is
// generated from it.
//
// "required" lists the fields every set of that type must have. reps may be
// replaced by rep_range, since routines often prescribe a range, not a number.

type setField uint8

const (
	fWeight setField = 1 << iota
	fReps
	fDistance
	fDuration
	fCustom
)

var setFieldNames = []struct {
	f    setField
	name string
}{
	{fWeight, "weight_kg"},
	{fReps, "reps"},
	{fDistance, "distance_meters"},
	{fDuration, "duration_seconds"},
	{fCustom, "custom_metric"},
}

func (s setField) names() []string {
	var out []string
	for _, n := range setFieldNames {
		if s&n.f != 0 {
			out = append(out, n.name)
		}
	}
	return out
}

type typeRule struct{ allowed, required setField }

// exerciseTypeRules maps an exercise template type to the set fields it takes.
// The first eight are the CustomExerciseType enum of the OpenAPI document (the
// types custom exercises can have, and which built-ins share). The last two
// are the Hevy app's stair-machine types, the only users of custom_metric
// ("floors or steps" in the document); their names are not in the document.
var exerciseTypeRules = map[string]typeRule{
	"weight_reps":              {fWeight | fReps, fWeight | fReps},
	"reps_only":                {fReps, fReps},
	"bodyweight_reps":          {fReps, fReps},
	"bodyweight_assisted_reps": {fWeight | fReps, fWeight | fReps},
	"duration":                 {fDuration, fDuration},
	"weight_duration":          {fWeight | fDuration, fWeight | fDuration},
	"distance_duration":        {fDistance | fDuration, fDistance | fDuration},
	"short_distance_weight":    {fDistance | fWeight, fDistance | fWeight},
	"floors_duration":          {fCustom | fDuration, fCustom | fDuration},
	"steps_duration":           {fCustom | fDuration, fCustom | fDuration},
}

// exerciseTypeTable renders the table as Markdown for the resource docs.
func exerciseTypeTable() string {
	keys := make([]string, 0, len(exerciseTypeRules))
	for k := range exerciseTypeRules {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("| Exercise type | Required in every set | Not allowed |\n|---|---|---|\n")
	all := fWeight | fReps | fDistance | fDuration | fCustom
	for _, k := range keys {
		r := exerciseTypeRules[k]
		req := strings.Join(r.required.names(), ", ")
		if r.required&fReps != 0 {
			req = strings.Replace(req, "reps", "reps (or rep_range)", 1)
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", k, req, strings.Join((all&^r.allowed).names(), ", "))
	}
	return b.String()
}

type presence int

const (
	absent presence = iota
	present
	unknownValue
)

func presenceOf(v attr.Value) presence {
	switch {
	case v.IsUnknown():
		return unknownValue
	case v.IsNull():
		return absent
	}
	return present
}

// setPresence says which fields of one set are configured.
type setPresence struct {
	weight, reps, distance, duration, custom, repRange presence
}

// checkSet returns one message per problem with a set of the given exercise
// type. Fields whose value is not known yet are never reported. ok is false
// when the type is not in the table (nothing can be checked).
func checkSet(exType string, p setPresence) (problems []string, ok bool) {
	rule, ok := exerciseTypeRules[exType]
	if !ok {
		return nil, false
	}
	got := map[setField]presence{fWeight: p.weight, fReps: p.reps, fDistance: p.distance, fDuration: p.duration, fCustom: p.custom}
	for _, n := range setFieldNames {
		if got[n.f] == present && rule.allowed&n.f == 0 {
			problems = append(problems, fmt.Sprintf("%s is not used by %s exercises; they take %s", n.name, exType, strings.Join(rule.allowed.names(), " and ")))
		}
	}
	if p.repRange == present && rule.allowed&fReps == 0 {
		problems = append(problems, fmt.Sprintf("rep_range is not used by %s exercises; they take %s", exType, strings.Join(rule.allowed.names(), " and ")))
	}
	for _, n := range setFieldNames {
		if rule.required&n.f == 0 || got[n.f] != absent {
			continue
		}
		if n.f == fReps && p.repRange != absent {
			continue // rep_range stands in for reps (or may still turn out to be set)
		}
		extra := ""
		if n.f == fReps {
			extra = " (or rep_range)"
		}
		problems = append(problems, fmt.Sprintf("%s%s is required for %s exercises", n.name, extra, exType))
	}
	return problems, true
}
