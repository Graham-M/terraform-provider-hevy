package provider

import (
	"fmt"
	"net/http"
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

func folderConfig(f *fakehevy.Server, title string) string {
	return providerConfig(f) + fmt.Sprintf(`
resource "hevy_routine_folder" "f" {
  title = %q
}
`, title)
}

func TestRoutineFolderCreateImportAbandon(t *testing.T) {
	f := fakehevy.New(t)
	f.AddFolder("Existing")
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{
				Config:           folderConfig(f, "tfacc-Push"),
				ConfigPlanChecks: emptyPlan(),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr("hevy_routine_folder.f", "title", "tfacc-Push"),
					tfresource.TestCheckResourceAttr("hevy_routine_folder.f", "id", "2"),
					// Created at index 0, pushing "Existing" down.
					tfresource.TestCheckResourceAttr("hevy_routine_folder.f", "index", "0"),
				),
			},
			{
				ResourceName:      "hevy_routine_folder.f",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// A folder created elsewhere pushes this one down; refresh shows it but
				// index is computed-only, so the plan stays empty.
				PreConfig:        func() { f.AddFolder("Newer") },
				Config:           folderConfig(f, "tfacc-Push"),
				ConfigPlanChecks: emptyPlan(),
				Check:            tfresource.TestCheckResourceAttr("hevy_routine_folder.f", "index", "1"),
			},
		},
	})
	// Destroy must not have tried to delete anything: abandon only.
	for _, r := range f.Requests() {
		if r.Method != "GET" && r.Method != "POST" {
			t.Errorf("unexpected %s %s", r.Method, r.Path)
		}
	}
	if n := len(f.Folders()); n != 3 {
		t.Errorf("abandoned folder should still exist in Hevy, fake has %d folders", n)
	}
}

// tfresource.UnitTest does not expose the warnings of a destroy, so the Delete
// method is called directly with a state built from the real schema.
func TestRoutineFolderDestroyWarns(t *testing.T) {
	r := &routineFolderResource{}
	var sch resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &sch)
	state := tfsdk.State{Schema: sch.Schema}
	if d := state.Set(t.Context(), &routineFolderModel{ID: types.StringValue("7"), Title: types.StringValue("Legs"), Index: types.Int64Value(0)}); d.HasError() {
		t.Fatal(d)
	}
	var resp resource.DeleteResponse
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("delete errored: %v", resp.Diagnostics)
	}
	ws := resp.Diagnostics.Warnings()
	if len(ws) != 1 {
		t.Fatalf("want exactly one warning, got %v", ws)
	}
	if !strings.Contains(ws[0].Summary(), "not deleted") ||
		!strings.Contains(ws[0].Detail(), "still exists in Hevy") ||
		!strings.Contains(ws[0].Detail(), "7") || !strings.Contains(ws[0].Detail(), "Legs") {
		t.Errorf("warning does not explain the abandon: %q / %q", ws[0].Summary(), ws[0].Detail())
	}
}

func TestRoutineFolderTitleChangeReplaces(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{Config: folderConfig(f, "One")},
			{
				Config: folderConfig(f, "Two"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_routine_folder.f", plancheck.ResourceActionReplace)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: tfresource.TestCheckResourceAttr("hevy_routine_folder.f", "title", "Two"),
			},
		},
	})
	// The old folder is abandoned, not deleted: both still exist.
	if n := len(f.Folders()); n != 2 {
		t.Errorf("expected old and new folder in Hevy, got %d", n)
	}
}

func TestRoutineFolderRemovedOutOfBandIsRecreated(t *testing.T) {
	f := fakehevy.New(t)
	var oldID string
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{
			{
				Config: folderConfig(f, "Vanishing"),
				Check: func(s *terraform.State) error {
					oldID = s.RootModule().Resources["hevy_routine_folder.f"].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() { f.RemoveFolder(1) },
				Config:    folderConfig(f, "Vanishing"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_routine_folder.f", plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(s *terraform.State) error {
					if now := s.RootModule().Resources["hevy_routine_folder.f"].Primary.ID; now == oldID {
						return fmt.Errorf("folder was not recreated (id %s)", now)
					}
					return nil
				},
			},
		},
	})
}

func TestRoutineFolderImportMissing(t *testing.T) {
	f := fakehevy.New(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []tfresource.TestStep{{
			Config:        folderConfig(f, "x"),
			ResourceName:  "hevy_routine_folder.f",
			ImportState:   true,
			ImportStateId: "4242",
			ExpectError:   regexp.MustCompile(`(?i)Cannot import non-existent remote object`),
		}},
	})
}

func TestRoutineFolderFakeRejectsUpdateAndDelete(t *testing.T) {
	// The fake must behave like the real API: no PUT or DELETE route.
	f := fakehevy.New(t)
	f.AddFolder("x")
	for _, m := range []string{"PUT", "DELETE"} {
		code, err := rawStatus(f, m, "/v1/routine_folders/1")
		if err != nil || (code != 404 && code != 405) {
			t.Errorf("%s: status %d err %v", m, code, err)
		}
	}
}

func TestRoutineFolderDataSource(t *testing.T) {
	f := fakehevy.New(t)
	for i := range 12 {
		f.AddFolder(fmt.Sprintf("Folder %02d", i))
	}
	f.AddFolder("Dup")
	f.AddFolder("Dup")
	dsTest(t, f, `data "hevy_routine_folder" "byid" { id = "3" }`,
		tfresource.TestCheckResourceAttr("data.hevy_routine_folder.byid", "title", "Folder 02"),
		tfresource.TestCheckResourceAttr("data.hevy_routine_folder.byid", "id", "3"),
		tfresource.TestCheckResourceAttr("data.hevy_routine_folder.byid", "index", "11"),
	)
	dsTest(t, f, `data "hevy_routine_folder" "bytitle" { title = "Folder 00" }`,
		tfresource.TestCheckResourceAttr("data.hevy_routine_folder.bytitle", "id", "1"),
		tfresource.TestCheckResourceAttr("data.hevy_routine_folder.bytitle", "index", "13"),
	)
}

func TestRoutineFolderDataSourceErrors(t *testing.T) {
	f := fakehevy.New(t)
	f.AddFolder("Dup")
	f.AddFolder("Dup")
	f.AddFolder("Solo")
	dsErr(t, f, `data "hevy_routine_folder" "x" { id = "999" }`, `Routine folder not found`)
	dsErr(t, f, `data "hevy_routine_folder" "x" { title = "solo" }`, `matching is exact, including case`)
	dsErr(t, f, `data "hevy_routine_folder" "x" { title = "Dup" }`, `Ambiguous routine folder title[\s\S]*ids 2, 1`)
	dsErr(t, f, `data "hevy_routine_folder" "x" {}`, `(?i)exactly one of`)
	dsErr(t, f, `data "hevy_routine_folder" "x" {
  id    = "1"
  title = "Dup"
}`, `(?i)exactly one of|only one of|conflicting`)
}

// rawStatus sends a request straight to the fake and returns the status code.
func rawStatus(f *fakehevy.Server, method, path string) (int, error) {
	req, err := http.NewRequest(method, f.URL+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("api-key", fakehevy.TestAPIKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}
