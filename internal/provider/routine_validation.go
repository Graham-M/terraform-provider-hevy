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
// The table only FORBIDS fields that do not belong to a type; it never
// REQUIRES one. Hevy routines routinely leave weight (or reps, duration...)
// blank to be filled in during the workout, or prescribe a rep_range instead
// of reps. For rep-based types reps and rep_range are alternatives: either
// may be given, not both.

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

// exerciseTypeRules maps an exercise template type to the set fields it takes.
// The first eight are the CustomExerciseType enum of the OpenAPI document (the
// types custom exercises can have, and which built-ins share). The last two
// are the Hevy app's stair-machine types, the only users of custom_metric
// ("floors or steps" in the document); their names are not in the document.
var exerciseTypeRules = map[string]setField{
	"weight_reps":              fWeight | fReps,
	"reps_only":                fReps,
	"bodyweight_reps":          fReps,
	"bodyweight_assisted_reps": fWeight | fReps,
	"duration":                 fDuration,
	"weight_duration":          fWeight | fDuration,
	"distance_duration":        fDistance | fDuration,
	"short_distance_weight":    fDistance | fWeight,
	"floors_duration":          fCustom | fDuration,
	"steps_duration":           fCustom | fDuration,
}

// exerciseTypeTable renders the table as Markdown for the resource docs.
func exerciseTypeTable() string {
	keys := make([]string, 0, len(exerciseTypeRules))
	for k := range exerciseTypeRules {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("| Exercise type | Allowed set fields | Not allowed |\n|---|---|---|\n")
	all := fWeight | fReps | fDistance | fDuration | fCustom
	for _, k := range keys {
		allowed := exerciseTypeRules[k]
		a := strings.Join(allowed.names(), ", ")
		if allowed&fReps != 0 {
			a = strings.Replace(a, "reps", "reps or rep_range", 1)
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", k, a, strings.Join((all&^allowed).names(), ", "))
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
// when the type is not in the table (nothing can be checked). Nothing is ever
// reported as missing, only as not belonging to the type (or reps together
// with rep_range).
func checkSet(exType string, p setPresence) (problems []string, ok bool) {
	allowed, ok := exerciseTypeRules[exType]
	if !ok {
		return nil, false
	}
	got := map[setField]presence{fWeight: p.weight, fReps: p.reps, fDistance: p.distance, fDuration: p.duration, fCustom: p.custom}
	for _, n := range setFieldNames {
		if got[n.f] == present && allowed&n.f == 0 {
			problems = append(problems, fmt.Sprintf("%s is not used by %s exercises; they take %s", n.name, exType, strings.Join(allowed.names(), " and ")))
		}
	}
	if p.repRange == present && allowed&fReps == 0 {
		problems = append(problems, fmt.Sprintf("rep_range is not used by %s exercises; they take %s", exType, strings.Join(allowed.names(), " and ")))
	}
	if p.reps == present && p.repRange == present && allowed&fReps != 0 {
		problems = append(problems, "reps and rep_range cannot both be set; use reps for a fixed number or rep_range for a range")
	}
	return problems, true
}
