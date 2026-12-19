package provider

import (
	"math"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestLbToKg(t *testing.T) {
	for _, c := range []struct{ in, want float64 }{{0, 0}, {1, 0.45359237}, {225, 102.05828325}, {45, 20.41165665}, {0.5, 0.226796185}} {
		if got, err := lbToKg(c.in); err != nil || !near(got, c.want) {
			t.Errorf("lbToKg(%v) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	if _, err := lbToKg(-1); err == nil {
		t.Error("negative weight accepted")
	}
}

func TestRoundTo(t *testing.T) {
	for _, c := range []struct{ w, inc, want float64 }{
		{101.2, 2.5, 100}, {101.3, 2.5, 102.5}, {101.25, 2.5, 102.5}, {101.24, 2.5, 100}, {103.75, 2.5, 105}, {0, 2.5, 0}, {1, 2.5, 0}, {1.25, 2.5, 2.5},
		{102.05828325, 2.5, 102.5}, {20.4, 1.25, 20}, {-101.25, 2.5, -102.5}, {7, 5, 5}, {8, 5, 10},
		{0.3, 0.1, 0.3},        // no 0.30000000000000004
		{100.04, 0.01, 100.04}, // fine increments
		{12345.6, 1000, 12000}, // coarse increments
		{2.5, 2.5, 2.5}, {100, 100, 100},
	} {
		if got, err := roundTo(c.w, c.inc); err != nil || got != c.want {
			t.Errorf("roundTo(%v, %v) = %v, %v; want %v", c.w, c.inc, got, err, c.want)
		}
	}
	for _, inc := range []float64{0, -2.5, math.NaN()} {
		if _, err := roundTo(100, inc); err == nil {
			t.Errorf("increment %v accepted", inc)
		}
	}
}

func TestE1RM(t *testing.T) {
	for _, c := range []struct{ w, reps, want float64 }{
		{100, 1, 100}, {100, 5, 100 * (1 + 5.0/30)}, {100, 10, 133.333333333}, {60, 30, 120}, {0, 5, 0}, {82.5, 3, 90.75}, {100, 1.5, 105},
	} {
		if got, err := e1rm(c.w, c.reps); err != nil || !near(got, c.want) {
			t.Errorf("e1rm(%v, %v) = %v, %v; want %v", c.w, c.reps, got, err, c.want)
		}
	}
	for _, c := range [][2]float64{{100, 0}, {100, -3}, {100, 0.5}, {-5, 5}} {
		if _, err := e1rm(c[0], c[1]); err == nil {
			t.Errorf("e1rm(%v, %v) accepted", c[0], c[1])
		}
	}
}

func TestProgress(t *testing.T) {
	for _, c := range []struct {
		last, step float64
		hit        bool
		want       float64
	}{
		{100, 2.5, true, 102.5}, {100, 2.5, false, 100}, {100, -10, true, 90}, {0, 2.5, true, 2.5}, {0.1, 0.2, true, 0.3}, {100, 0, true, 100},
	} {
		if got := progress(c.last, c.step, c.hit); got != c.want {
			t.Errorf("progress(%v, %v, %v) = %v; want %v", c.last, c.step, c.hit, got, c.want)
		}
	}
}

// The functions as Terraform calls them (needs Terraform 1.8+).
func TestProviderFunctionsFromTerraform(t *testing.T) {
	f := fakehevy.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: providerConfig(f) + `
output "kg"       { value = provider::hevy::lb_to_kg(225) }
output "plates"   { value = provider::hevy::round_to(provider::hevy::lb_to_kg(225), 2.5) }
output "e1rm"     { value = provider::hevy::e1rm(100, 5) }
output "single"   { value = provider::hevy::e1rm(140, 1) }
output "up"       { value = provider::hevy::progress(100, 2.5, true) }
output "hold"     { value = provider::hevy::progress(100, 2.5, false) }
output "float_noise" { value = provider::hevy::round_to(45 * 0.6, 2.5) }
output "float_noise_lb" { value = provider::hevy::lb_to_kg(45 * 0.6) }
output "float_noise_e1rm" { value = provider::hevy::e1rm(45 * 0.6, 5) }
output "float_noise_progress" { value = provider::hevy::progress(45 * 0.6, 0.1 * 3, true) }
output "chained"  { value = provider::hevy::round_to(provider::hevy::progress(provider::hevy::lb_to_kg(135), 2.5, true), 2.5) }
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckOutput("kg", "102.05828325"),
				resource.TestCheckOutput("plates", "102.5"),
				resource.TestCheckOutput("e1rm", "116.666666667"),
				resource.TestCheckOutput("single", "140"),
				resource.TestCheckOutput("up", "102.5"),
				resource.TestCheckOutput("hold", "100"),
				resource.TestCheckOutput("chained", "62.5"),
				// 45*0.6 is not exactly representable; Terraform must still hand it over.
				resource.TestCheckOutput("float_noise", "27.5"),
				resource.TestCheckOutput("float_noise_lb", "12.24699399"),
				resource.TestCheckOutput("float_noise_e1rm", "31.5"),
				resource.TestCheckOutput("float_noise_progress", "27.3"),
			),
		}},
	})
}

func TestProviderFunctionErrorsFromTerraform(t *testing.T) {
	f := fakehevy.New(t)
	for cfg, want := range map[string]string{
		`provider::hevy::round_to(100, 0)`:      `increment must be greater than 0`,
		`provider::hevy::round_to(100, -2.5)`:   `increment must be greater than 0`,
		`provider::hevy::e1rm(100, 0)`:          `reps must be at least 1`,
		`provider::hevy::lb_to_kg(-5)`:          `must not be negative`,
		`provider::hevy::e1rm(null, 5)`:         `(?i)null`,
		`provider::hevy::progress(100, 2.5, 1)`: `(?i)bool|invalid|convert`,
	} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders(),
			Steps: []resource.TestStep{{
				Config:      providerConfig(f) + "\noutput \"x\" { value = " + cfg + " }\n",
				ExpectError: regexp.MustCompile(want),
			}},
		})
	}
}
