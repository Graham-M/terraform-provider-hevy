package provider

import (
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

func hset(workout, start, typ string, w float64, reps int) fakehevy.HistoryEntry {
	return fakehevy.HistoryEntry{WorkoutID: workout, WorkoutTitle: "Day " + workout, WorkoutStartTime: start, WorkoutEndTime: start, WeightKg: &w, Reps: &reps, SetType: typ}
}

func TestExerciseHistoryDataSource(t *testing.T) {
	f := fakehevy.New(t)
	// Out of order on purpose. The latest session (w3) has a warmup heavier than
	// nothing, a normal 100x5, a heavier dropset (ignored) and a failure 100x6.
	f.AddHistory("TEST0001",
		hset("w2", "2026-02-01T10:00:00Z", "normal", 90, 8),
		hset("w3", "2026-03-01T10:00:00Z", "warmup", 140, 3),
		hset("w3", "2026-03-01T10:00:00Z", "normal", 100, 5),
		hset("w3", "2026-03-01T10:00:00Z", "dropset", 120, 2),
		hset("w3", "2026-03-01T10:00:00Z", "failure", 100, 6),
		hset("w1", "2026-01-01T10:00:00Z", "normal", 110, 1),
	)
	dsTest(t, f, `data "hevy_exercise_history" "h" { exercise_template_id = "TEST0001" }`,
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "id", "TEST0001"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "sessions_count", "3"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "entries.#", "6"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "entries.0.workout_id", "w2"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "entries.0.set_type", "normal"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "entries.0.weight_kg", "90"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "entries.0.reps", "8"),
		resource.TestCheckNoResourceAttr("data.hevy_exercise_history.h", "entries.0.rpe"),
		// Top set: heaviest normal/failure of w3 is 100; the failure set has more reps.
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "last_top_set_weight_kg", "100"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "last_top_set_reps", "6"),
		// Best e1RM over non-warmups: 100x6 = 120; 120x2 = 128 (dropset counts); 110x1 = 110; 90x8 = 114.
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "best_e1rm_kg", "128"),
	)
}

func TestExerciseHistoryDateWindow(t *testing.T) {
	f := fakehevy.New(t)
	f.AddHistory("TEST0001",
		hset("w1", "2026-01-01T10:00:00Z", "normal", 110, 1),
		hset("w2", "2026-02-01T10:00:00Z", "normal", 90, 8),
		hset("w3", "2026-03-01T10:00:00Z", "normal", 100, 5),
	)
	dsTest(t, f, `data "hevy_exercise_history" "h" {
  exercise_template_id = "TEST0001"
  start_date           = "2026-01-15"
  end_date             = "2026-02-28"
}`,
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "sessions_count", "1"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "last_top_set_weight_kg", "90"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "last_top_set_reps", "8"),
	)
	// Full date-times work too, and the end day is inclusive.
	dsTest(t, f, `data "hevy_exercise_history" "h" {
  exercise_template_id = "TEST0001"
  start_date           = "2026-03-01T10:00:00Z"
  end_date             = "2026-03-01"
}`, resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "sessions_count", "1"))
	dsErr(t, f, `data "hevy_exercise_history" "h" {
  exercise_template_id = "TEST0001"
  start_date           = "last tuesday"
}`, `neither an ISO 8601`)
	dsErr(t, f, `data "hevy_exercise_history" "h" {
  exercise_template_id = "TEST0001"
  start_date           = "2026-03-01"
  end_date             = "2026-01-01"
}`, `end_date is before start_date`)
}

func TestExerciseHistoryNone(t *testing.T) {
	f := fakehevy.New(t)
	dsTest(t, f, `data "hevy_exercise_history" "h" { exercise_template_id = "TEST0002" }

output "weight_is_null" { value = data.hevy_exercise_history.h.last_top_set_weight_kg == null }
output "e1rm_is_null" { value = data.hevy_exercise_history.h.best_e1rm_kg == null }
output "reps_is_null" { value = data.hevy_exercise_history.h.last_top_set_reps == null }
`,
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "sessions_count", "0"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "entries.#", "0"),
		resource.TestCheckOutput("weight_is_null", "true"),
		resource.TestCheckOutput("e1rm_is_null", "true"),
		resource.TestCheckOutput("reps_is_null", "true"),
	)
}

// A bodyweight exercise has no weight: the top set is the one with most reps.
func TestExerciseHistoryBodyweight(t *testing.T) {
	f := fakehevy.New(t)
	r1, r2 := 8, 11
	f.AddHistory("TEST0005",
		fakehevy.HistoryEntry{WorkoutID: "a", WorkoutStartTime: "2026-01-01T10:00:00Z", Reps: &r1, SetType: "normal"},
		fakehevy.HistoryEntry{WorkoutID: "a", WorkoutStartTime: "2026-01-01T10:00:00Z", Reps: &r2, SetType: "normal"},
	)
	dsTest(t, f, `data "hevy_exercise_history" "h" { exercise_template_id = "TEST0005" }
output "weight_is_null" { value = data.hevy_exercise_history.h.last_top_set_weight_kg == null }`,
		resource.TestCheckOutput("weight_is_null", "true"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "last_top_set_reps", "11"),
		resource.TestCheckResourceAttr("data.hevy_exercise_history.h", "sessions_count", "1"),
	)
}

func fp(v float64) *float64 { return &v }

func TestSummarize(t *testing.T) {
	d := func(day int) string { return time.Date(2026, 1, day, 9, 0, 0, 0, time.UTC).Format(time.RFC3339) }
	set := func(id string, day int, typ string, w, reps float64) hevy.HistorySet {
		return hevy.HistorySet{WorkoutID: id, WorkoutStartTime: d(day), SetType: typ, WeightKg: fp(w), Reps: fp(reps)}
	}
	t.Run("empty", func(t *testing.T) {
		s := summarize(nil)
		if s.Sessions != 0 || s.TopSetWeight != nil || s.TopSetReps != nil || s.BestE1RM != nil {
			t.Errorf("%+v", s)
		}
	})
	t.Run("warmup-only latest session is skipped for the top set but counted", func(t *testing.T) {
		s := summarize([]hevy.HistorySet{set("new", 9, "warmup", 60, 5), set("old", 2, "normal", 80, 5)})
		if s.Sessions != 2 || *s.TopSetWeight != 80 || *s.TopSetReps != 5 {
			t.Errorf("%+v", s)
		}
	})
	t.Run("only warmups: no top set, no e1rm", func(t *testing.T) {
		s := summarize([]hevy.HistorySet{set("a", 1, "warmup", 60, 5)})
		if s.Sessions != 1 || s.TopSetWeight != nil || s.TopSetReps != nil || s.BestE1RM != nil {
			t.Errorf("%+v", s)
		}
	})
	t.Run("input order does not matter and ties prefer reps", func(t *testing.T) {
		in := []hevy.HistorySet{set("a", 5, "normal", 100, 3), set("a", 5, "normal", 100, 5), set("b", 1, "normal", 200, 1)}
		for _, perm := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}} {
			p := []hevy.HistorySet{in[perm[0]], in[perm[1]], in[perm[2]]}
			if s := summarize(p); *s.TopSetWeight != 100 || *s.TopSetReps != 5 {
				t.Errorf("%v: %+v", perm, s)
			}
		}
	})
	t.Run("same start time: the later id wins, deterministically", func(t *testing.T) {
		s := summarize([]hevy.HistorySet{set("a", 1, "normal", 50, 5), set("b", 1, "normal", 60, 5)})
		if *s.TopSetWeight != 60 {
			t.Errorf("%+v", s)
		}
	})
	t.Run("zero or missing weight and reps never produce an e1rm", func(t *testing.T) {
		s := summarize([]hevy.HistorySet{{WorkoutID: "a", SetType: "normal", WeightKg: fp(0), Reps: fp(5)}, {WorkoutID: "a", SetType: "normal", WeightKg: fp(50), Reps: fp(0)}, {WorkoutID: "a", SetType: "normal", WeightKg: fp(50)}})
		if s.BestE1RM != nil {
			t.Errorf("%+v", *s.BestE1RM)
		}
	})
}
