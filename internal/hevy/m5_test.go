package hevy_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

func f64(v float64) *float64 { return &v }

func TestBodyMeasurementLifecycle(t *testing.T) {
	f := fakehevy.New(t)
	c := newClient(t, f.URL, &recorder{})
	ctx := context.Background()

	if _, err := c.GetBodyMeasurement(ctx, "2024-08-14"); !errors.Is(err, hevy.ErrNotFound) {
		t.Fatalf("missing date: %v", err)
	}
	m := hevy.BodyMeasurement{Date: "2024-08-14", WeightKg: f64(80.5), Waist: f64(80), RightCalf: f64(37.5)}
	if err := c.CreateBodyMeasurement(ctx, m); err != nil {
		t.Fatal(err)
	}
	// 409 on the same date, as a typed APIError.
	err := c.CreateBodyMeasurement(ctx, m)
	var ae *hevy.APIError
	if !errors.As(err, &ae) || ae.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate create: %v", err)
	}
	got, err := c.GetBodyMeasurement(ctx, "2024-08-14")
	if err != nil || got.Date != "2024-08-14" || *got.WeightKg != 80.5 || *got.Waist != 80 || *got.RightCalf != 37.5 || got.LeanMassKg != nil {
		t.Fatalf("get: %+v %v", got, err)
	}
	// PUT overwrites everything: weight is dropped (null) when not sent.
	if err := c.UpdateBodyMeasurement(ctx, hevy.BodyMeasurement{Date: "2024-08-14", FatPercent: f64(18.5)}); err != nil {
		t.Fatal(err)
	}
	got, _ = c.GetBodyMeasurement(ctx, "2024-08-14")
	if got.WeightKg != nil || got.Waist != nil || *got.FatPercent != 18.5 {
		t.Fatalf("after update: %+v", got)
	}
	if err := c.UpdateBodyMeasurement(ctx, hevy.BodyMeasurement{Date: "2030-01-01"}); !errors.Is(err, hevy.ErrNotFound) {
		t.Fatalf("update of missing: %v", err)
	}
	// Bad dates never reach the network.
	n := len(f.Requests())
	if err := c.CreateBodyMeasurement(ctx, hevy.BodyMeasurement{Date: "14/08/2024"}); err == nil {
		t.Error("bad date accepted")
	}
	if _, err := c.GetBodyMeasurement(ctx, "nope"); err == nil {
		t.Error("bad date accepted")
	}
	if len(f.Requests()) != n {
		t.Error("a request was sent for a bad date")
	}
}

func TestExerciseHistoryDatesAndShape(t *testing.T) {
	f := fakehevy.New(t)
	reps := 5
	mk := func(id, start string, w float64) fakehevy.HistoryEntry {
		return fakehevy.HistoryEntry{WorkoutID: id, WorkoutTitle: id, WorkoutStartTime: start, WorkoutEndTime: start, WeightKg: f64(w), Reps: &reps, SetType: "normal"}
	}
	f.AddHistory("TEST0001", mk("w2", "2024-02-01T10:00:00Z", 100), mk("w1", "2024-01-01T10:00:00Z", 90), mk("w3", "2024-03-01T10:00:00Z", 110))
	c := newClient(t, f.URL, &recorder{})
	all, err := c.ExerciseHistory(context.Background(), "TEST0001", time.Time{}, time.Time{})
	if err != nil || len(all) != 3 || all[0].WorkoutID != "w2" || *all[0].WeightKg != 100 || *all[0].Reps != 5 || all[0].TemplateID != "TEST0001" {
		t.Fatalf("all: %+v %v", all, err)
	}
	mid, err := c.ExerciseHistory(context.Background(), "TEST0001", time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 15, 0, 0, 0, 0, time.UTC))
	if err != nil || len(mid) != 1 || mid[0].WorkoutID != "w2" {
		t.Fatalf("window: %+v %v", mid, err)
	}
	none, err := c.ExerciseHistory(context.Background(), "NOSUCH", time.Time{}, time.Time{})
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("empty: %+v %v", none, err)
	}
}

func TestCreateExerciseTemplateIDQuirk(t *testing.T) {
	for name, opts := range map[string][]fakehevy.Option{"integer id (as documented)": nil, "string id": {fakehevy.WithStringTemplateIDs()}} {
		t.Run(name, func(t *testing.T) {
			f := fakehevy.New(t, opts...)
			c := newClient(t, f.URL, &recorder{})
			ctx := context.Background()
			if _, err := c.Templates(ctx); err != nil { // fill the cache
				t.Fatal(err)
			}
			id, err := c.CreateExerciseTemplate(ctx, hevy.CustomExercise{Title: "tfacc-Thing", ExerciseType: "weight_reps", EquipmentCategory: "cable", MuscleGroup: "chest"})
			if err == nil {
				t.Fatalf("invalid equipment accepted (id %q)", id)
			}
			id, err = c.CreateExerciseTemplate(ctx, hevy.CustomExercise{Title: "tfacc-Thing", ExerciseType: "weight_reps", EquipmentCategory: "machine", MuscleGroup: "chest", OtherMuscles: []string{"triceps"}})
			if err != nil || id != "9001" {
				t.Fatalf("create: %q %v", id, err)
			}
			tpl, err := c.GetExerciseTemplate(ctx, id)
			if err != nil || tpl.Title != "tfacc-Thing" || !tpl.IsCustom || tpl.PrimaryMuscleGroup != "chest" || tpl.Equipment != "machine" ||
				len(tpl.SecondaryMuscleGroups) != 1 || tpl.Type != "weight_reps" {
				t.Fatalf("get: %+v %v", tpl, err)
			}
			// The cache was dropped by the create.
			tpls, _ := c.Templates(ctx)
			if _, ok := tpls.ByID(id); !ok {
				t.Error("template cache not refreshed after create")
			}
		})
	}
}

func TestCreateExerciseTemplateLimit(t *testing.T) {
	f := fakehevy.New(t, fakehevy.WithCustomExerciseLimit(1)) // the default set already has one custom
	c := newClient(t, f.URL, &recorder{})
	_, err := c.CreateExerciseTemplate(context.Background(), hevy.CustomExercise{Title: "x", ExerciseType: "duration", EquipmentCategory: "none", MuscleGroup: "other"})
	var ae *hevy.APIError
	if !errors.As(err, &ae) || ae.StatusCode != http.StatusForbidden {
		t.Fatalf("limit: %v", err)
	}
}
