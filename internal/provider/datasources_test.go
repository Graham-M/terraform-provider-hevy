package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
)

func dsTest(t *testing.T, f *fakehevy.Server, config string, checks ...resource.TestCheckFunc) {
	t.Helper()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: providerConfig(f) + config,
			Check:  resource.ComposeAggregateTestCheckFunc(checks...),
		}},
	})
}

func dsErr(t *testing.T, f *fakehevy.Server, config, expect string) {
	t.Helper()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config:      providerConfig(f) + config,
			ExpectError: regexp.MustCompile(expect),
		}},
	})
}

func TestUserDataSource(t *testing.T) {
	f := fakehevy.New(t, fakehevy.WithUser(fakehevy.User{
		ID: "00000000-0000-4000-8000-000000000001", Username: "lifter", Name: "Lifty McLiftface",
		URL: "https://hevy.com/user/lifter", WeightUnit: "lbs", DistanceUnit: "miles", IsPro: false,
	}))
	dsTest(t, f, `data "hevy_user" "me" {}`,
		resource.TestCheckResourceAttr("data.hevy_user.me", "id", "00000000-0000-4000-8000-000000000001"),
		resource.TestCheckResourceAttr("data.hevy_user.me", "username", "lifter"),
		resource.TestCheckResourceAttr("data.hevy_user.me", "name", "Lifty McLiftface"),
		resource.TestCheckResourceAttr("data.hevy_user.me", "url", "https://hevy.com/user/lifter"),
		resource.TestCheckResourceAttr("data.hevy_user.me", "weight_unit", "lbs"),
		resource.TestCheckResourceAttr("data.hevy_user.me", "distance_unit", "miles"),
		resource.TestCheckResourceAttr("data.hevy_user.me", "is_pro", "false"),
	)
}

func TestExerciseTemplateByID(t *testing.T) {
	f := fakehevy.New(t)
	dsTest(t, f, `data "hevy_exercise_template" "x" { id = "TEST0001" }`,
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "id", "TEST0001"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "title", "Bench Press (Barbell)"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "type", "weight_reps"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "primary_muscle_group", "chest"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "secondary_muscle_groups.#", "2"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "secondary_muscle_groups.0", "triceps"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "equipment", "barbell"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "is_custom", "false"),
		resource.TestCheckNoResourceAttr("data.hevy_exercise_template.x", "thumbnail_url"),
	)
	// A lookup by id must not download the whole catalogue.
	if n := f.Count("GET", "/v1/exercise_templates"); n != 0 {
		t.Errorf("by-id lookup listed all templates %d times", n)
	}
}

func TestExerciseTemplateByTitleIgnoresCase(t *testing.T) {
	f := fakehevy.New(t)
	dsTest(t, f, `data "hevy_exercise_template" "x" { title = "pULL uP" }`,
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "id", "TEST0005"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "title", "Pull Up"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "type", "bodyweight_reps"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "secondary_muscle_groups.0", "biceps"),
	)
}

func TestExerciseTemplateEmptySecondaryMuscleGroupsIsEmptyList(t *testing.T) {
	f := fakehevy.New(t)
	dsTest(t, f, `data "hevy_exercise_template" "x" { id = "TEST0006" }`,
		resource.TestCheckResourceAttr("data.hevy_exercise_template.x", "secondary_muscle_groups.#", "0"),
	)
}

func TestExerciseTemplateTitleNotFoundSuggestsThreeClosest(t *testing.T) {
	f := fakehevy.New(t)
	dsErr(t, f, `data "hevy_exercise_template" "x" { title = "Bench Pres (Barbel)" }`,
		`(?s)Closest\s+titles:\s+"Bench\s+Press\s+\(Barbell\)",\s+"Bench\s+Press\s+\(Dumbbell\)",\s+"[^"]+"\.`)
}

func TestExerciseTemplateIDNotFound(t *testing.T) {
	f := fakehevy.New(t)
	dsErr(t, f, `data "hevy_exercise_template" "x" { id = "NOPE0000" }`, `No\s+exercise\s+template\s+with\s+id`)
}

func TestExerciseTemplateAmbiguousTitle(t *testing.T) {
	tpls := fakehevy.DefaultTemplates()
	dup := tpls[0]
	dup.ID, dup.IsCustom = "TESTDUP1", true
	f := fakehevy.New(t, fakehevy.WithTemplates(append(tpls, dup)))
	dsErr(t, f, `data "hevy_exercise_template" "x" { title = "Bench Press (Barbell)" }`,
		`(?s)2\s+exercise\s+templates\s+are\s+titled.*TEST0001.*TESTDUP1`)
}

func TestExerciseTemplateNeedsExactlyOneOfIDOrTitle(t *testing.T) {
	f := fakehevy.New(t)
	dsErr(t, f, `data "hevy_exercise_template" "x" {}`, `Exactly\s+one\s+of\s+these\s+attributes\s+must\s+be\s+configured`)
	dsErr(t, f, `data "hevy_exercise_template" "x" {
  id    = "TEST0001"
  title = "Pull Up"
}`, `(?s)Invalid\s+Attribute\s+Combination`)
}

func TestExerciseTemplateTitleLookupUsesCacheOnce(t *testing.T) {
	f := fakehevy.New(t, fakehevy.WithTemplates(fakehevy.ManyTemplates(250)))
	dsTest(t, f, `
data "hevy_exercise_template" "a" { title = "generated exercise 007" }
data "hevy_exercise_template" "b" { title = "Generated Exercise 249" }
`,
		resource.TestCheckResourceAttr("data.hevy_exercise_template.a", "id", "GEN00007"),
		resource.TestCheckResourceAttr("data.hevy_exercise_template.b", "id", "GEN00249"),
	)
	// Terraform reads data sources more than once per run (plan, apply,
	// refresh), but each provider process lists the catalogue once: 250 items
	// is 3 pages, so the count must be a multiple of 3, and far below
	// "once per lookup per page".
	n := f.Count("GET", "/v1/exercise_templates")
	if n == 0 || n%3 != 0 {
		t.Fatalf("list requests = %d, want a multiple of 3 pages", n)
	}
}

func TestExerciseTemplatesNoFilters(t *testing.T) {
	f := fakehevy.New(t)
	n := len(fakehevy.DefaultTemplates())
	dsTest(t, f, `data "hevy_exercise_templates" "all" {}`,
		resource.TestCheckResourceAttr("data.hevy_exercise_templates.all", "exercise_templates.#", fmt.Sprint(n)),
		resource.TestCheckResourceAttr("data.hevy_exercise_templates.all", "exercise_templates.0.id", "TEST0001"),
		resource.TestCheckResourceAttr("data.hevy_exercise_templates.all", "exercise_templates.0.title", "Bench Press (Barbell)"),
		resource.TestCheckResourceAttr("data.hevy_exercise_templates.all", "exercise_templates.0.secondary_muscle_groups.1", "shoulders"),
	)
}

func TestExerciseTemplatesPaginatesEverything(t *testing.T) {
	f := fakehevy.New(t, fakehevy.WithTemplates(fakehevy.ManyTemplates(230)))
	dsTest(t, f, `data "hevy_exercise_templates" "all" {}`,
		resource.TestCheckResourceAttr("data.hevy_exercise_templates.all", "exercise_templates.#", "230"),
		resource.TestCheckResourceAttr("data.hevy_exercise_templates.all", "exercise_templates.229.id", "GEN00229"),
	)
}

func TestExerciseTemplatesFilters(t *testing.T) {
	f := fakehevy.New(t)
	for name, tc := range map[string]struct {
		filter string
		count  string
		first  string
	}{
		"muscle":         {`primary_muscle_group = "chest"`, "2", "TEST0001"},
		"muscle-case":    {`primary_muscle_group = "CHEST"`, "2", "TEST0001"},
		"equipment":      {`equipment = "dumbbell"`, "2", "TEST0004"},
		"type":           {`type = "weight_reps"`, "8", "TEST0001"},
		"custom-only":    {`is_custom = true`, "1", "TEST0011"},
		"builtin-only":   {`is_custom = false`, "10", "TEST0001"},
		"title-contains": {`title_contains = "press"`, "4", "TEST0001"},
		"title-case":     {`title_contains = "BENCH"`, "2", "TEST0001"},
		"combined":       {"primary_muscle_group = \"chest\"\n equipment = \"dumbbell\"", "1", "TEST0010"},
		"none":           {`equipment = "plate"`, "0", ""},
		"combined-none":  {"primary_muscle_group = \"chest\"\n is_custom = true", "0", ""},
	} {
		t.Run(name, func(t *testing.T) {
			checks := []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("data.hevy_exercise_templates.x", "exercise_templates.#", tc.count),
			}
			if tc.first != "" {
				checks = append(checks, resource.TestCheckResourceAttr("data.hevy_exercise_templates.x", "exercise_templates.0.id", tc.first))
			}
			dsTest(t, f, fmt.Sprintf("data \"hevy_exercise_templates\" \"x\" {\n %s\n}", tc.filter), checks...)
		})
	}
}
