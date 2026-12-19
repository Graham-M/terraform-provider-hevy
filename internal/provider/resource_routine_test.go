package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// Template ids in the fake: TEST0001 Bench Press (Barbell) weight_reps,
// TEST0004 Bicep Curl (Dumbbell) weight_reps, TEST0005 Pull Up
// bodyweight_reps, TEST0006 Plank duration, TEST0007 Running (Treadmill)
// distance_duration.

const pushDayBody = `
  exercise {
    exercise_template_id = "TEST0001"
    rest_seconds         = 120
    notes                = "Elbows tucked."
    set {
      type      = "warmup"
      weight_kg = 62.5
      reps      = 8
    }
    set {
      type      = "normal"
      weight_kg = 102.5
      reps      = 5
    }
    set {
      type      = "failure"
      weight_kg = 60
      rep_range {
        start = 8
        end   = 12
      }
    }
  }
  exercise {
    exercise_template_id = "TEST0004"
    superset_id          = 0
    set {
      type      = "normal"
      weight_kg = 14.5
      reps      = 12
    }
  }
`

func routineConfig(f *fakehevy.Server, head, body string) string {
	return providerConfig(f) + fmt.Sprintf("\nresource \"hevy_routine\" \"r\" {\n%s%s\n}\n", head, body)
}

func routineID(s *terraform.State, out *string) error {
	rs, ok := s.RootModule().Resources["hevy_routine.r"]
	if !ok {
		return fmt.Errorf("hevy_routine.r not in state")
	}
	*out = rs.Primary.ID
	return nil
}

func planAction(a plancheck.ResourceActionType) tfresource.ConfigPlanChecks {
	return tfresource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_routine.r", a)},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
}

func onlyRoutine(f *fakehevy.Server) (fakehevy.Routine, error) {
	rs := f.Routines()
	if len(rs) != 1 {
		return fakehevy.Routine{}, fmt.Errorf("fake has %d routines, want 1", len(rs))
	}
	return rs[0], nil
}

func templateIDs(r fakehevy.Routine) string {
	var ids []string
	for _, e := range r.Exercises {
		ids = append(ids, e.ExerciseTemplateID)
	}
	return strings.Join(ids, ",")
}

func TestRoutineCreateUpdateReorderMoveFolderImport(t *testing.T) {
	f := fakehevy.New(t)
	f.AddFolder("Folder A") // id 1
	f.AddFolder("Folder B") // id 2
	const reordered = `
  exercise {
    exercise_template_id = "TEST0004"
    superset_id          = 0
    set {
      type      = "normal"
      weight_kg = 16
      reps      = 10
    }
  }
  exercise {
    exercise_template_id = "TEST0001"
    rest_seconds         = 90
    set {
      type      = "normal"
      weight_kg = 102.5
      reps      = 6
    }
  }
  exercise {
    exercise_template_id = "TEST0005"
    set {
      type = "normal"
      reps = 10
    }
  }
`
	var id string
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{
				Config:           routineConfig(f, "  title = \"Push Day\"\n  notes = \"Mondays\"\n  folder_id = \"1\"\n", pushDayBody),
				ConfigPlanChecks: planAction(plancheck.ResourceActionCreate),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error { return routineID(s, &id) },
					tfresource.TestCheckResourceAttr("hevy_routine.r", "title", "Push Day"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "folder_id", "1"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.#", "2"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.0.set.#", "3"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.0.set.0.weight_kg", "62.5"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.0.set.1.weight_kg", "102.5"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.0.set.2.rep_range.end", "12"),
					tfresource.TestMatchResourceAttr("hevy_routine.r", "id", regexp.MustCompile(`^00000000-0000-4000-8000-\d{12}$`)),
					func(*terraform.State) error {
						r, err := onlyRoutine(f)
						if err != nil {
							return err
						}
						if r.Title != "Push Day" || templateIDs(r) != "TEST0001,TEST0004" || r.FolderID == nil || *r.FolderID != 1 {
							return fmt.Errorf("unexpected routine in fake: %+v", r)
						}
						if r.Exercises[0].Notes[0] != "Elbows tucked." || *r.Exercises[0].Sets[1].WeightKg != 102.5 {
							return fmt.Errorf("exercise 0 wrong: %+v", r.Exercises[0])
						}
						return nil
					},
				),
			},
			{
				// A second plan with nothing changed is empty (also checked by every step's post-apply plan).
				Config:           routineConfig(f, "  title = \"Push Day\"\n  notes = \"Mondays\"\n  folder_id = \"1\"\n", pushDayBody),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				// Reorder exercises, change sets, add and drop exercises: one PUT with the full list.
				Config:           routineConfig(f, "  title = \"Push Day\"\n  notes = \"Mondays\"\n  folder_id = \"1\"\n", reordered),
				ConfigPlanChecks: planAction(plancheck.ResourceActionUpdate),
				Check: func(s *terraform.State) error {
					var now string
					if err := routineID(s, &now); err != nil || now != id {
						return fmt.Errorf("id changed on update: %s -> %s (%v)", id, now, err)
					}
					r, err := onlyRoutine(f)
					if err != nil {
						return err
					}
					if templateIDs(r) != "TEST0004,TEST0001,TEST0005" {
						return fmt.Errorf("order/contents wrong: %s", templateIDs(r))
					}
					if r.Exercises[1].RestSeconds == nil || *r.Exercises[1].RestSeconds != 90 || len(r.Exercises[1].Sets) != 1 || *r.Exercises[1].Sets[0].Reps != 6 {
						return fmt.Errorf("exercise 1 wrong: %+v", r.Exercises[1])
					}
					if len(r.Exercises[1].Notes) != 0 {
						return fmt.Errorf("removed note survived: %v", r.Exercises[1].Notes)
					}
					return nil
				},
			},
			{
				// Move to another folder: an in-place update, same id.
				Config:           routineConfig(f, "  title = \"Push Day\"\n  notes = \"Mondays\"\n  folder_id = \"2\"\n", reordered),
				ConfigPlanChecks: planAction(plancheck.ResourceActionUpdate),
				Check: func(*terraform.State) error {
					r, err := onlyRoutine(f)
					if err != nil || r.FolderID == nil || *r.FolderID != 2 || r.ID != id {
						return fmt.Errorf("folder not moved in place: %+v %v", r, err)
					}
					return nil
				},
			},
			{
				// Back to the default folder.
				Config:           routineConfig(f, "  title = \"Push Day\"\n  notes = \"Mondays\"\n", reordered),
				ConfigPlanChecks: planAction(plancheck.ResourceActionUpdate),
				Check: func(*terraform.State) error {
					if r, _ := onlyRoutine(f); r.FolderID != nil {
						return fmt.Errorf("folder not cleared: %v", *r.FolderID)
					}
					return nil
				},
			},
			{
				ResourceName:      "hevy_routine.r",
				ImportState:       true,
				ImportStateVerify: true,
				// The documented routine response has no routine notes.
				ImportStateVerifyIgnore: []string{"notes"},
			},
		},
	})
	// 1 POST, 3 PUTs, one more PUT: destroy renames.
	if n := f.Count("POST", "/v1/routines"); n != 1 {
		t.Errorf("POST /v1/routines %d times, want 1", n)
	}
	if n := f.Count("PUT", "/v1/routines/"+id); n != 4 {
		t.Errorf("PUT %d times, want 3 updates + 1 rename", n)
	}
}

func TestRoutineLooseApiEncodingsGiveEmptyPlans(t *testing.T) {
	// The fake returns unset numbers as 0, unset rep_range as {0,0}, unset
	// notes as "" and whole numbers as 60.0.
	f := fakehevy.New(t, fakehevy.WithRoutineQuirks())
	const body = `
  exercise {
    exercise_template_id = "TEST0001"
    set {
      type      = "normal"
      weight_kg = 60
      reps      = 10
    }
    set {
      type      = "dropset"
      weight_kg = 62.3
      reps      = 8
    }
    set {
      type      = "normal"
      weight_kg = 0
      reps      = 0
    }
  }
  exercise {
    exercise_template_id = "TEST0006"
    rest_seconds         = 0
    notes                = ""
    set {
      type             = "normal"
      duration_seconds = 45
    }
  }
`
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{
				Config:           routineConfig(f, "  title = \"Quirky\"\n", body),
				ConfigPlanChecks: planAction(plancheck.ResourceActionCreate),
				Check:            tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.0.set.1.weight_kg", "62.3"),
			},
			{
				// A refresh sees the quirky response; the plan stays empty.
				Config:           routineConfig(f, "  title = \"Quirky\"\n", body),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckNoResourceAttr("hevy_routine.r", "exercise.0.set.0.rep_range.start"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.0.set.2.weight_kg", "0"),
					tfresource.TestCheckResourceAttr("hevy_routine.r", "exercise.1.rest_seconds", "0"),
				),
			},
			{
				// Imported, the zeros read as unset (nothing says they were written).
				ResourceName:            "hevy_routine.r",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"exercise.0.set.2.weight_kg", "exercise.0.set.2.reps", "exercise.1.rest_seconds", "exercise.1.notes"},
			},
		},
	})
}

func TestRoutineDriftIsCorrected(t *testing.T) {
	f := fakehevy.New(t)
	f.AddFolder("Folder A")
	head := "  title = \"Push Day\"\n"
	var id string
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{Config: routineConfig(f, head, pushDayBody), Check: func(s *terraform.State) error { return routineID(s, &id) }},
			{
				// Edited in the app: title, folder, a weight, an extra exercise.
				PreConfig: func() {
					f.EditRoutine(id, func(r *fakehevy.Routine) {
						r.Title = "Renamed in the app"
						one := 1
						r.FolderID = &one
						w := 70.0
						r.Exercises[0].Sets[0].WeightKg = &w
						r.Exercises = append(r.Exercises, fakehevy.RoutineExercise{
							ExerciseTemplateID: "TEST0006",
							Sets:               []fakehevy.RoutineSet{{Type: "normal"}},
						})
					})
				},
				Config:           routineConfig(f, head, pushDayBody),
				ConfigPlanChecks: planAction(plancheck.ResourceActionUpdate),
				Check: func(*terraform.State) error {
					r, err := onlyRoutine(f)
					if err != nil {
						return err
					}
					if r.Title != "Push Day" || r.FolderID != nil || *r.Exercises[0].Sets[0].WeightKg != 62.5 || len(r.Exercises) != 2 {
						return fmt.Errorf("drift not corrected: %+v", r)
					}
					return nil
				},
			},
		},
	})
}

func TestRoutineRemovedOutOfBandIsRecreated(t *testing.T) {
	f := fakehevy.New(t)
	head := "  title = \"Vanishing\"\n"
	var oldID string
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{Config: routineConfig(f, head, pushDayBody), Check: func(s *terraform.State) error { return routineID(s, &oldID) }},
			{
				PreConfig:        func() { f.RemoveRoutine(oldID) },
				Config:           routineConfig(f, head, pushDayBody),
				ConfigPlanChecks: planAction(plancheck.ResourceActionCreate), // Read dropped it from state
				Check: func(s *terraform.State) error {
					var now string
					if err := routineID(s, &now); err != nil || now == oldID || len(f.Routines()) != 1 {
						return fmt.Errorf("not recreated: old %s new %s (%v)", oldID, now, err)
					}
					return nil
				},
			},
		},
	})
}

func TestRoutineImportMissing(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:        routineConfig(f, "  title = \"x\"\n", pushDayBody),
			ResourceName:  "hevy_routine.r",
			ImportState:   true,
			ImportStateId: "00000000-0000-4000-8000-999999999999",
			ExpectError:   regexp.MustCompile(`(?i)Cannot import non-existent remote object`),
		}},
	})
}

func abandonConfig(f *fakehevy.Server) string {
	return fmt.Sprintf("\nprovider \"hevy\" {\n  api_key      = %q\n  base_url     = %q\n  destroy_mode = \"abandon\"\n}\n", fakehevy.TestAPIKey, f.URL) +
		"\nresource \"hevy_routine\" \"r\" {\n  title = \"Leg Day\"\n" + pushDayBody + "\n}\n"
}

func TestRoutineDestroyRenames(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    []tfresource.TestStep{{Config: routineConfig(f, "  title = \"Leg Day\"\n", pushDayBody)}},
	})
	r, err := onlyRoutine(f)
	if err != nil || r.Title != "[destroyed] Leg Day" {
		t.Fatalf("routine after destroy: %+v %v", r, err)
	}
	// The rest of the routine is intact: the rename PUT sent everything.
	if len(r.Exercises) != 2 || len(r.Exercises[0].Sets) != 3 || *r.Exercises[0].Sets[1].WeightKg != 102.5 {
		t.Errorf("rename lost content: %+v", r.Exercises)
	}
	for _, rq := range f.Requests() {
		if rq.Method == "DELETE" {
			t.Errorf("a DELETE was sent: %s", rq.Path)
		}
	}
}

func TestRoutineDestroyAbandons(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    []tfresource.TestStep{{Config: abandonConfig(f)}},
	})
	r, err := onlyRoutine(f)
	if err != nil || r.Title != "Leg Day" {
		t.Fatalf("routine after abandon: %+v %v", r, err)
	}
	if n := f.Count("PUT", "/v1/routines/"+r.ID); n != 0 {
		t.Errorf("abandon sent %d PUTs", n)
	}
}

// directDelete calls Delete with a state built from the real schema (UnitTest
// cannot expose the warnings of a destroy).
func directDelete(t *testing.T, f *fakehevy.Server, mode string, m routineModel) resource.DeleteResponse {
	t.Helper()
	c, err := hevy.New(hevy.Options{BaseURL: f.URL, APIKey: fakehevy.TestAPIKey})
	if err != nil {
		t.Fatal(err)
	}
	r := &routineResource{resourceBase{client: c, destroyMode: mode}}
	var sch resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &sch)
	state := tfsdk.State{Schema: sch.Schema}
	if d := state.Set(t.Context(), &m); d.HasError() {
		t.Fatal(d)
	}
	var resp resource.DeleteResponse
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
	return resp
}

func seedRoutine(t *testing.T, f *fakehevy.Server, title string) routineModel {
	t.Helper()
	c, err := hevy.New(hevy.Options{BaseURL: f.URL, APIKey: fakehevy.TestAPIKey})
	if err != nil {
		t.Fatal(err)
	}
	w := 100.0
	reps := int64(5)
	got, err := c.CreateRoutine(t.Context(), hevy.Routine{Title: title, Exercises: []hevy.RoutineExercise{
		{TemplateID: "TEST0001", Sets: []hevy.RoutineSet{{Type: "normal", WeightKg: &w, Reps: &reps}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return fromAPI(got, routineModel{})
}

func TestRoutineDeleteWarnings(t *testing.T) {
	const sentence = "Hevy doesn't let you delete leg day. It has been renamed. You may skip it at your own risk."

	t.Run("rename", func(t *testing.T) {
		f := fakehevy.New(t)
		m := seedRoutine(t, f, "Leg Day")
		resp := directDelete(t, f, DestroyModeRename, m)
		ws := resp.Diagnostics.Warnings()
		if resp.Diagnostics.HasError() || len(ws) != 1 || !strings.Contains(ws[0].Detail(), sentence) || !strings.Contains(ws[0].Detail(), "[destroyed] Leg Day") {
			t.Fatalf("diagnostics: %v", resp.Diagnostics)
		}
		if r, _ := onlyRoutine(f); r.Title != "[destroyed] Leg Day" {
			t.Errorf("title %q", r.Title)
		}
	})
	t.Run("does not double prefix", func(t *testing.T) {
		f := fakehevy.New(t)
		m := seedRoutine(t, f, "[destroyed] Leg Day")
		before := f.Count("PUT", "/v1/routines/"+m.ID.ValueString())
		resp := directDelete(t, f, DestroyModeRename, m)
		ws := resp.Diagnostics.Warnings()
		if resp.Diagnostics.HasError() || len(ws) != 1 || !strings.Contains(ws[0].Detail(), sentence) {
			t.Fatalf("diagnostics: %v", resp.Diagnostics)
		}
		if r, _ := onlyRoutine(f); r.Title != "[destroyed] Leg Day" || f.Count("PUT", "/v1/routines/"+m.ID.ValueString()) != before {
			t.Errorf("title %q, PUTs %d", r.Title, f.Count("PUT", "/v1/routines/"+m.ID.ValueString()))
		}
	})
	t.Run("abandon", func(t *testing.T) {
		f := fakehevy.New(t)
		m := seedRoutine(t, f, "Leg Day")
		resp := directDelete(t, f, DestroyModeAbandon, m)
		ws := resp.Diagnostics.Warnings()
		if resp.Diagnostics.HasError() || len(ws) != 1 || !strings.Contains(ws[0].Detail(), "still exists in Hevy") || strings.Contains(ws[0].Detail(), sentence) {
			t.Fatalf("diagnostics: %v", resp.Diagnostics)
		}
		if r, _ := onlyRoutine(f); r.Title != "Leg Day" {
			t.Errorf("abandon changed the title: %q", r.Title)
		}
		if f.Count("PUT", "/v1/routines/"+m.ID.ValueString()) != 0 {
			t.Error("abandon sent a PUT")
		}
	})
	t.Run("already gone", func(t *testing.T) {
		f := fakehevy.New(t)
		m := seedRoutine(t, f, "Leg Day")
		f.RemoveRoutine(m.ID.ValueString())
		resp := directDelete(t, f, DestroyModeRename, m)
		ws := resp.Diagnostics.Warnings()
		if resp.Diagnostics.HasError() || len(ws) != 1 || !strings.Contains(ws[0].Summary(), "already gone") {
			t.Fatalf("diagnostics: %v", resp.Diagnostics)
		}
	})
	t.Run("rename failure is an error", func(t *testing.T) {
		f := fakehevy.New(t)
		m := seedRoutine(t, f, "Leg Day")
		f.Fail("PUT", "/v1/routines/"+m.ID.ValueString(), 400, 99, "")
		resp := directDelete(t, f, DestroyModeRename, m)
		if !resp.Diagnostics.HasError() {
			t.Fatal("a failed rename must not look like a success")
		}
	})
}

func TestRoutineValidationErrors(t *testing.T) {
	f := fakehevy.New(t)
	cases := []struct {
		name, body, want string
	}{
		{"duration on a weight_reps exercise", `
  exercise {
    exercise_template_id = "TEST0001"
    set {
      type      = "normal"
      weight_kg = 60
      reps      = 5
    }
    set {
      type             = "normal"
      weight_kg        = 60
      reps             = 5
      duration_seconds = 30
    }
  }`, `(?s)Routine "Bad Day".*exercise 1.*Bench Press \(Barbell\).*weight_reps.*set 2.*duration_seconds is not used`},
		{"missing reps", `
  exercise {
    exercise_template_id = "TEST0004"
    set {
      type      = "normal"
      weight_kg = 10
    }
  }`, `(?s)Routine "Bad Day".*exercise 1.*Bicep Curl \(Dumbbell\).*set 1.*reps \(or rep_range\) is required`},
		{"weight on a duration exercise, second exercise", `
  exercise {
    exercise_template_id = "TEST0001"
    set {
      type      = "normal"
      weight_kg = 60
      reps      = 5
    }
  }
  exercise {
    exercise_template_id = "TEST0006"
    set {
      type             = "normal"
      duration_seconds = 30
      weight_kg        = 5
    }
  }`, `(?s)exercise 2.*Plank.*type "duration".*set 1.*weight_kg is not used`},
		{"missing duration", `
  exercise {
    exercise_template_id = "TEST0006"
    set {
      type = "normal"
    }
  }`, `(?s)Plank.*set 1.*duration_seconds is required`},
		{"distance_duration needs both", `
  exercise {
    exercise_template_id = "TEST0007"
    set {
      type             = "normal"
      duration_seconds = 600
    }
  }`, `(?s)Running \(Treadmill\).*set 1.*distance_meters is required`},
		{"rep_range on a duration exercise", `
  exercise {
    exercise_template_id = "TEST0006"
    set {
      type             = "normal"
      duration_seconds = 30
      rep_range {
        start = 1
        end   = 2
      }
    }
  }`, `(?s)Plank.*set 1.*rep_range is not used`},
		{"custom_metric on weight_reps", `
  exercise {
    exercise_template_id = "TEST0001"
    set {
      type          = "normal"
      weight_kg     = 1
      reps          = 1
      custom_metric = 3
    }
  }`, `(?s)Bench Press.*set 1.*custom_metric is not used`},
		{"reversed rep_range", `
  exercise {
    exercise_template_id = "TEST0001"
    set {
      type      = "normal"
      weight_kg = 1
      rep_range {
        start = 12
        end   = 8
      }
    }
  }`, `(?s)Bench Press.*set 1.*rep_range end \(8\) is below start \(12\)`},
		{"unknown template", `
  exercise {
    exercise_template_id = "NOPE1234"
    set {
      type = "normal"
      reps = 1
    }
  }`, `(?s)Routine "Bad Day".*exercise 1.*no exercise template with ID "NOPE1234".*data source`},
		{"no exercise blocks", ``, `(?s)needs at least one exercise block`},
		{"no set blocks", `
  exercise {
    exercise_template_id = "TEST0001"
  }`, `(?s)exercise 1: needs at least one set block`},
		{"bad set type", `
  exercise {
    exercise_template_id = "TEST0001"
    set {
      type      = "heavy"
      weight_kg = 1
      reps      = 1
    }
  }`, `(?s)heavy`},
		{"negative weight", `
  exercise {
    exercise_template_id = "TEST0001"
    set {
      type      = "normal"
      weight_kg = -5
      reps      = 1
    }
  }`, `(?s)weight_kg`},
		{"non-numeric folder", ``, `(?s)folder ID`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			head := "  title = \"Bad Day\"\n"
			if c.name == "non-numeric folder" {
				head += "  folder_id = \"abc\"\n"
			}
			tfresource.UnitTest(t, tfresource.TestCase{
				ProtoV6ProviderFactories: testProviders(),
				Steps: []tfresource.TestStep{{
					Config:      routineConfig(f, head, c.body),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(strings.ReplaceAll(c.want, " ", `\s+`)),
				}},
			})
		})
	}
	if n := f.Count("POST", "/v1/routines"); n != 0 {
		t.Errorf("invalid routines reached the API (%d POSTs)", n)
	}
}

func TestRoutineValidationSkipsUnknownValues(t *testing.T) {
	f := fakehevy.New(t)
	// Template id, folder id and a set field are unknown until apply, so the
	// plan cannot be checked and must still go through. Terraform plans again
	// with the real values just before apply, and that is checked (see the
	// next test).
	cfg := providerConfig(f) + `
resource "hevy_routine_folder" "f" {
  title = "Folder"
}
resource "hevy_routine" "r" {
  title     = "Late Bound"
  folder_id = hevy_routine_folder.f.id
  exercise {
    exercise_template_id = hevy_routine_folder.f.id != "" ? "TEST0001" : "TEST0002"
    set {
      type      = "normal"
      weight_kg = 60
      reps      = 5
    }
  }
  exercise {
    exercise_template_id = "TEST0004"
    set {
      type      = "normal"
      weight_kg = 10
      reps      = hevy_routine_folder.f.id != "" ? 5 : 6
    }
  }
}
`
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:           cfg,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
		}},
	})
	if r, err := onlyRoutine(f); err != nil || templateIDs(r) != "TEST0001,TEST0004" || r.FolderID == nil {
		t.Errorf("routine: %+v %v", r, err)
	}
}

func TestRoutineAPIErrorsSurface(t *testing.T) {
	f := fakehevy.New(t)
	f.Fail("POST", "/v1/routines", 403, 1, "")
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:      routineConfig(f, "  title = \"Fifth\"\n", pushDayBody),
			ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+create\s+routine.*403`),
		}},
	})
}

func TestRoutineFolderMustExist(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:      routineConfig(f, "  title = \"x\"\n  folder_id = \"999\"\n", pushDayBody),
			ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+create\s+routine.*400.*folder\s+999\s+not\s+found`),
		}},
	})
}

func TestRoutineValidationRunsAgainWhenValuesBecomeKnown(t *testing.T) {
	f := fakehevy.New(t)
	cfg := providerConfig(f) + `
resource "hevy_routine_folder" "f" {
  title = "Folder"
}
resource "hevy_routine" "r" {
  title = "Late Bad"
  exercise {
    exercise_template_id = hevy_routine_folder.f.id != "" ? "TEST0006" : "TEST0001"
    set {
      type      = "normal"
      weight_kg = 60
      reps      = 5
    }
  }
}
`
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:      cfg,
			ExpectError: regexp.MustCompile(`(?s)Late\s+Bad.*Plank.*set\s+1.*weight_kg\s+is\s+not\s+used`),
		}},
	})
	if n := f.Count("POST", "/v1/routines"); n != 0 {
		t.Errorf("an invalid routine reached the API (%d POSTs)", n)
	}
}
