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
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
)

func measurementConfig(f *fakehevy.Server, body string) string {
	return providerConfig(f) + fmt.Sprintf("\nresource \"hevy_body_measurement\" \"m\" {\n%s\n}\n", body)
}

func TestBodyMeasurementCreateUpdateImportAbandon(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{
				Config:           measurementConfig(f, `date = "2026-03-01"`+"\nweight_kg = 80.5\nwaist = 81\nright_calf = 37.5"),
				ConfigPlanChecks: emptyPlan(),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr("hevy_body_measurement.m", "date", "2026-03-01"),
					tfresource.TestCheckResourceAttr("hevy_body_measurement.m", "weight_kg", "80.5"),
					tfresource.TestCheckResourceAttr("hevy_body_measurement.m", "waist", "81"),
					tfresource.TestCheckNoResourceAttr("hevy_body_measurement.m", "fat_percent"),
				),
			},
			{
				// An update sends the full object: weight_kg is removed from the
				// config, so it must be null in Hevy afterwards.
				Config:           measurementConfig(f, `date = "2026-03-01"`+"\nfat_percent = 18.5\nwaist = 80"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_body_measurement.m", plancheck.ResourceActionUpdate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check: func(*terraform.State) error {
					m := f.BodyMeasurements()
					if len(m) != 1 || m[0].WeightKg != nil || m[0].RightCalf != nil || *m[0].FatPercent != 18.5 || *m[0].Waist != 80 {
						return fmt.Errorf("Hevy has %+v", m)
					}
					return nil
				},
			},
			{
				ResourceName:                         "hevy_body_measurement.m",
				ImportState:                          true,
				ImportStateId:                        "2026-03-01",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "date",
			},
		},
	})
	for _, r := range f.Requests() {
		if r.Method == "DELETE" {
			t.Errorf("destroy called %s %s", r.Method, r.Path)
		}
	}
	if len(f.BodyMeasurements()) != 1 {
		t.Error("an abandoned measurement should still exist in Hevy")
	}
}

func TestBodyMeasurementExistingDateSuggestsImport(t *testing.T) {
	f := fakehevy.New(t)
	w := 70.0
	f.AddBodyMeasurement(fakehevy.BodyMeasurement{Date: "2026-03-02", WeightKg: &w})
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:      measurementConfig(f, `date = "2026-03-02"`+"\nweight_kg = 71"),
			ExpectError: regexp.MustCompile(`(?s)already exists for 2026-03-02.*terraform import hevy_body_measurement\.<name> 2026-03-02`),
		}},
	})
	if m := f.BodyMeasurements(); *m[0].WeightKg != 70 {
		t.Error("the existing entry was overwritten")
	}
}

func TestBodyMeasurementImportThenApplyOverwrites(t *testing.T) {
	f := fakehevy.New(t)
	w, waist := 70.0, 90.0
	f.AddBodyMeasurement(fakehevy.BodyMeasurement{Date: "2026-03-03", WeightKg: &w, Waist: &waist})
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{
				Config:             measurementConfig(f, `date = "2026-03-03"`+"\nweight_kg = 71"),
				ResourceName:       "hevy_body_measurement.m",
				ImportState:        true,
				ImportStateId:      "2026-03-03",
				ImportStatePersist: true,
			},
			{
				Config: measurementConfig(f, `date = "2026-03-03"`+"\nweight_kg = 71"),
				Check: func(*terraform.State) error {
					if m := f.BodyMeasurements(); *m[0].WeightKg != 71 || m[0].Waist != nil {
						return fmt.Errorf("Hevy has %+v", m[0])
					}
					return nil
				},
			},
		},
	})
}

func TestBodyMeasurementDateChangeReplacesAndDriftIsSeen(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{Config: measurementConfig(f, `date = "2026-04-01"`+"\nweight_kg = 80")},
			{
				// Someone edited the entry in the app: refresh shows the drift and apply repairs it.
				PreConfig: func() {
					v := 99.0
					f.AddBodyMeasurement(fakehevy.BodyMeasurement{Date: "2026-04-01", WeightKg: &v})
				},
				Config: measurementConfig(f, `date = "2026-04-01"`+"\nweight_kg = 80"),
				Check:  tfresource.TestCheckResourceAttr("hevy_body_measurement.m", "weight_kg", "80"),
			},
			{
				Config: measurementConfig(f, `date = "2026-04-02"`+"\nweight_kg = 80"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_body_measurement.m", plancheck.ResourceActionReplace)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
	if n := len(f.BodyMeasurements()); n != 2 {
		t.Errorf("old and new entry should both exist (no delete), have %d", n)
	}
}

func TestBodyMeasurementRemovedOutOfBandIsRecreated(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{Config: measurementConfig(f, `date = "2026-05-01"`+"\nweight_kg = 80")},
			{
				PreConfig: func() { f.RemoveBodyMeasurement("2026-05-01") },
				Config:    measurementConfig(f, `date = "2026-05-01"`+"\nweight_kg = 80"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_body_measurement.m", plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestBodyMeasurementDateValidation(t *testing.T) {
	f := fakehevy.New(t)
	for date, want := range map[string]string{"01/02/2026": "YYYY-MM-DD", "2026-02-30": "not a real calendar date", "2026-1-5": "YYYY-MM-DD"} {
		tfresource.UnitTest(t, tfresource.TestCase{
			ProtoV6ProviderFactories: testProviders(),
			Steps:                    []tfresource.TestStep{{Config: measurementConfig(f, fmt.Sprintf("date = %q", date)), ExpectError: regexp.MustCompile(want)}},
		})
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:        measurementConfig(f, `date = "2026-05-01"`),
			ResourceName:  "hevy_body_measurement.m",
			ImportState:   true,
			ImportStateId: "yesterday",
			ExpectError:   regexp.MustCompile("Invalid import ID"),
		}},
	})
}

func TestBodyMeasurementDestroyWarns(t *testing.T) {
	r := &bodyMeasurementResource{}
	var sch resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &sch)
	state := tfsdk.State{Schema: sch.Schema}
	m := bodyMeasurementFromAPIForTest("2026-06-01")
	if d := state.Set(t.Context(), &m); d.HasError() {
		t.Fatal(d)
	}
	var resp resource.DeleteResponse
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
	ws := resp.Diagnostics.Warnings()
	if resp.Diagnostics.HasError() || len(ws) != 1 || !strings.Contains(ws[0].Detail(), "still exists in Hevy") || !strings.Contains(ws[0].Detail(), "2026-06-01") {
		t.Errorf("diags: %v", resp.Diagnostics)
	}
}

func bodyMeasurementFromAPIForTest(date string) bodyMeasurementModel {
	m := bodyMeasurementModel{Date: types.StringValue(date), PictureURL: types.StringNull()}
	for _, f := range measurementFields {
		*f.model(&m) = types.Float64Null()
	}
	return m
}
