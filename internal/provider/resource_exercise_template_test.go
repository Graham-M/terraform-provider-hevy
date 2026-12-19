package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
)

func customConfig(f *fakehevy.Server, title, extra string) string {
	return providerConfig(f) + fmt.Sprintf(`
resource "hevy_exercise_template" "x" {
  title              = %q
  exercise_type      = "weight_reps"
  equipment_category = "machine"
  muscle_group       = "chest"
  %s
}
`, title, extra)
}

func TestCustomExerciseCreateImportAbandon(t *testing.T) {
	for name, opts := range map[string][]fakehevy.Option{"integer id as documented": nil, "string id": {fakehevy.WithStringTemplateIDs()}} {
		t.Run(name, func(t *testing.T) {
			f := fakehevy.New(t, opts...)
			tfresource.UnitTest(t, tfresource.TestCase{
				ProtoV6ProviderFactories: testProviders(),
				Steps: []tfresource.TestStep{
					{
						Config:           customConfig(f, "tfacc-Chest Thing", `other_muscles = ["triceps", "shoulders"]`),
						ConfigPlanChecks: emptyPlan(),
						Check: tfresource.ComposeAggregateTestCheckFunc(
							tfresource.TestCheckResourceAttr("hevy_exercise_template.x", "id", "9001"), // a string in state either way
							tfresource.TestCheckResourceAttr("hevy_exercise_template.x", "is_custom", "true"),
							tfresource.TestCheckResourceAttr("hevy_exercise_template.x", "other_muscles.#", "2"),
						),
					},
					{ResourceName: "hevy_exercise_template.x", ImportState: true, ImportStateVerify: true},
				},
			})
			for _, r := range f.Requests() {
				if r.Method == "DELETE" {
					t.Errorf("destroy called %s %s", r.Method, r.Path)
				}
			}
			var found bool
			for _, tpl := range f.Templates() {
				found = found || tpl.Title == "tfacc-Chest Thing"
			}
			if !found {
				t.Error("an abandoned exercise should still exist in Hevy")
			}
		})
	}
}

func TestCustomExerciseNoOtherMusclesIsStable(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:           customConfig(f, "tfacc-Plain", ""),
			ConfigPlanChecks: emptyPlan(),
			Check:            tfresource.TestCheckResourceAttr("hevy_exercise_template.x", "other_muscles.#", "0"),
		}},
	})
}

func TestCustomExerciseDuplicateTitleSuggestsImport(t *testing.T) {
	f := fakehevy.New(t)
	// The seeded custom template, with different case.
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:      customConfig(f, "TFACC-custom cable thing", ""),
			ExpectError: regexp.MustCompile(`(?s)already exists.*terraform import hevy_exercise_template\.<name> TEST0011`),
		}},
	})
	// A built-in one: no import suggestion, since it cannot be imported.
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:      customConfig(f, "Pull Up", ""),
			ExpectError: regexp.MustCompile(`(?s)built-in exercise is already called.*TEST0005`),
		}},
	})
	for _, r := range f.Requests() {
		if r.Method == "POST" {
			t.Errorf("a create was sent: %s", r.Path)
		}
	}
}

func TestCustomExerciseChangeReplaces(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{Config: customConfig(f, "tfacc-One", "")},
			{
				// The old exercise cannot be deleted and titles must be unique, so a
				// replacement under the same title is refused at plan time...
				Config:      customConfig(f, "tfacc-One", `other_muscles = ["biceps"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)needs a new title.*other_muscles`),
			},
			{
				// ...and works under a new title.
				Config: customConfig(f, "tfacc-Two", `other_muscles = ["biceps"]`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_exercise_template.x", plancheck.ResourceActionReplace)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestCustomExerciseValidationAndLimit(t *testing.T) {
	f := fakehevy.New(t)
	for _, c := range []struct{ cfg, want string }{
		{strings.Replace(customConfig(f, "x", ""), `"weight_reps"`, `"cardio"`, 1), `exercise_type`},
		{strings.Replace(customConfig(f, "x", ""), `"machine"`, `"cable"`, 1), `equipment_category`},
		{customConfig(f, "x", `other_muscles = ["toes"]`), `other_muscles`},
		{customConfig(f, "", ""), `title`},
	} {
		tfresource.UnitTest(t, tfresource.TestCase{
			ProtoV6ProviderFactories: testProviders(),
			Steps:                    []tfresource.TestStep{{Config: c.cfg, ExpectError: regexp.MustCompile(c.want)}},
		})
	}
	// The free-account limit is the API's 403, surfaced verbatim.
	limited := fakehevy.New(t, fakehevy.WithCustomExerciseLimit(1))
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    []tfresource.TestStep{{Config: customConfig(limited, "tfacc-Eighth", ""), ExpectError: regexp.MustCompile(`exceeds-custom-exercise-limit`)}},
	})
}

func TestCustomExerciseImportRefusesBuiltIn(t *testing.T) {
	f := fakehevy.New(t)
	for id, want := range map[string]string{"TEST0001": "built-in exercise", "NOPE": "no exercise template"} {
		tfresource.UnitTest(t, tfresource.TestCase{
			ProtoV6ProviderFactories: testProviders(),
			Steps: []tfresource.TestStep{{
				Config: customConfig(f, "tfacc-Whatever", ""), ResourceName: "hevy_exercise_template.x",
				ImportState: true, ImportStateId: id, ExpectError: regexp.MustCompile("(?i)" + want),
			}},
		})
	}
}

func TestCustomExerciseDestroyWarns(t *testing.T) {
	r := &customExerciseResource{}
	var sch resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &sch)
	state := tfsdk.State{Schema: sch.Schema}
	m := customExerciseModel{ID: types.StringValue("9001"), Title: types.StringValue("Zottman"), ExerciseType: types.StringValue("weight_reps"), EquipmentCategory: types.StringValue("none"),
		MuscleGroup: types.StringValue("biceps"), OtherMuscles: types.SetValueMust(types.StringType, nil), IsCustom: types.BoolValue(true)}
	if d := state.Set(t.Context(), &m); d.HasError() {
		t.Fatal(d)
	}
	var resp resource.DeleteResponse
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
	ws := resp.Diagnostics.Warnings()
	if resp.Diagnostics.HasError() || len(ws) != 1 || !strings.Contains(ws[0].Detail(), "still exists in Hevy") || !strings.Contains(ws[0].Detail(), "Zottman") {
		t.Errorf("diags: %v", resp.Diagnostics)
	}
}
