package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Graham-M/terraform-provider-hevy/internal/fakehevy"
)

func noteConfig(f *fakehevy.Server, template, content string) string {
	return providerConfig(f) + fmt.Sprintf(`
resource "hevy_pinned_note" "n" {
  exercise_template_id = %q
  content              = %q
}
`, template, content)
}

// noteID reads the id of hevy_pinned_note.n from state.
func noteID(s *terraform.State, out *string) error {
	rs, ok := s.RootModule().Resources["hevy_pinned_note.n"]
	if !ok {
		return fmt.Errorf("hevy_pinned_note.n not in state")
	}
	*out = rs.Primary.ID
	return nil
}

func emptyPlan() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
}

func TestPinnedNoteCreateUpdateImport(t *testing.T) {
	f := fakehevy.New(t)
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config:           noteConfig(f, "TEST0001", "Elbows tucked"),
				ConfigPlanChecks: emptyPlan(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hevy_pinned_note.n", "exercise_template_id", "TEST0001"),
					resource.TestCheckResourceAttr("hevy_pinned_note.n", "content", "Elbows tucked"),
					resource.TestMatchResourceAttr("hevy_pinned_note.n", "id", regexp.MustCompile(`^00000000-0000-4000-8000-\d{12}$`)),
					resource.TestCheckResourceAttrSet("hevy_pinned_note.n", "created_at"),
					func(s *terraform.State) error { return noteID(s, &id) },
					func(*terraform.State) error {
						if n := f.PinnedNotes(); len(n) != 1 || n[0].Content != "Elbows tucked" {
							return fmt.Errorf("fake has %+v", n)
						}
						return nil
					},
				),
			},
			{
				// In-place update, not a replacement.
				Config: noteConfig(f, "TEST0001", "Elbows tucked, pause on the chest"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_pinned_note.n", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hevy_pinned_note.n", "content", "Elbows tucked, pause on the chest"),
					func(s *terraform.State) error {
						var now string
						if err := noteID(s, &now); err != nil {
							return err
						}
						if now != id {
							return fmt.Errorf("update changed the id from %s to %s", id, now)
						}
						if n := f.PinnedNotes(); len(n) != 1 || n[0].Content != "Elbows tucked, pause on the chest" {
							return fmt.Errorf("fake has %+v", n)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "hevy_pinned_note.n",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
	if f.Count("GET", "/v1/pinned_notes") == 0 {
		t.Error("refresh never listed pinned notes")
	}
	if got := len(f.PinnedNotes()); got != 0 {
		t.Errorf("destroy left %d notes in the fake", got)
	}
	if f.Count("DELETE", "/v1/pinned_notes/"+id) != 1 {
		t.Errorf("expected exactly one DELETE of %s", id)
	}
}

func TestPinnedNoteTemplateChangeReplaces(t *testing.T) {
	f := fakehevy.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{Config: noteConfig(f, "TEST0001", "a")},
			{
				Config: noteConfig(f, "TEST0002", "a"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_pinned_note.n", plancheck.ResourceActionReplace)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(*terraform.State) error {
					n := f.PinnedNotes()
					if len(n) != 1 || n[0].ExerciseTemplateID != "TEST0002" {
						return fmt.Errorf("old note not deleted or new one missing: %+v", n)
					}
					return nil
				},
			},
		},
	})
}

func TestPinnedNoteContentDriftIsCorrected(t *testing.T) {
	f := fakehevy.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{Config: noteConfig(f, "TEST0001", "wanted")},
			{
				// Someone edits the note in the app; the plan must show it and apply must restore it.
				PreConfig: func() {
					n := f.PinnedNotes()
					f.SetPinnedNoteContent(n[0].ID, "edited in the app")
				},
				Config: noteConfig(f, "TEST0001", "wanted"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_pinned_note.n", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(*terraform.State) error {
					if n := f.PinnedNotes(); n[0].Content != "wanted" {
						return fmt.Errorf("drift not corrected: %q", n[0].Content)
					}
					return nil
				},
			},
		},
	})
}

func TestPinnedNoteRemovedOutOfBandIsRecreated(t *testing.T) {
	f := fakehevy.New(t)
	var oldID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: noteConfig(f, "TEST0001", "gone soon"),
				Check:  func(s *terraform.State) error { return noteID(s, &oldID) },
			},
			{
				PreConfig: func() { f.RemovePinnedNote(oldID) },
				Config:    noteConfig(f, "TEST0001", "gone soon"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					// Read dropped it from state, so the plan is a create.
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("hevy_pinned_note.n", plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(s *terraform.State) error {
					var now string
					if err := noteID(s, &now); err != nil {
						return err
					}
					if now == oldID || len(f.PinnedNotes()) != 1 {
						return fmt.Errorf("not recreated: old %s new %s notes %+v", oldID, now, f.PinnedNotes())
					}
					return nil
				},
			},
		},
	})
}

func TestPinnedNoteImportMissing(t *testing.T) {
	f := fakehevy.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config:        noteConfig(f, "TEST0001", "x"),
			ResourceName:  "hevy_pinned_note.n",
			ImportState:   true,
			ImportStateId: "00000000-0000-4000-8000-999999999999",
			ExpectError:   regexp.MustCompile(`(?i)Cannot import non-existent remote object`),
		}},
	})
}

func TestPinnedNoteUnknownTemplateIsAnError(t *testing.T) {
	f := fakehevy.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config:      noteConfig(f, "NOPE", "x"),
			ExpectError: regexp.MustCompile(`Unable to create pinned note[\s\S]*HTTP 400`),
		}},
	})
}

func TestPinnedNoteContentValidation(t *testing.T) {
	f := fakehevy.New(t)
	for name, content := range map[string]string{"empty": "", "too long": strings.Repeat("x", 10001)} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders(),
				Steps: []resource.TestStep{{
					Config:      noteConfig(f, "TEST0001", content),
					ExpectError: regexp.MustCompile(`(?s)content.*(string length|characters)`),
				}},
			})
		})
	}
	if n := len(f.PinnedNotes()); n != 0 {
		t.Errorf("invalid config created %d notes", n)
	}
}

func TestPinnedNoteReadPaginates(t *testing.T) {
	f := fakehevy.New(t)
	// 150 notes pushes the one under test onto page 2 of the list.
	for i := range 150 {
		f.AddPinnedNote("TEST0002", fmt.Sprintf("filler %d", i))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config:           noteConfig(f, "TEST0001", "needle"),
			ConfigPlanChecks: emptyPlan(),
		}},
	})
	if f.Count("GET", "/v1/pinned_notes") < 2 {
		t.Error("expected a paginated list")
	}
}
