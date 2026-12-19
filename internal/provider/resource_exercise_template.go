package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

var (
	_ resource.Resource                = (*customExerciseResource)(nil)
	_ resource.ResourceWithConfigure   = (*customExerciseResource)(nil)
	_ resource.ResourceWithImportState = (*customExerciseResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*customExerciseResource)(nil)
)

// The enums of the OpenAPI document (CustomExerciseType, EquipmentCategory,
// MuscleGroup), used for plan-time validation.
var (
	customExerciseTypes = []string{"weight_reps", "reps_only", "bodyweight_reps", "bodyweight_assisted_reps", "duration", "weight_duration", "distance_duration", "short_distance_weight"}
	equipmentCategories = []string{"none", "barbell", "dumbbell", "kettlebell", "machine", "plate", "resistance_band", "suspension", "other"}
	muscleGroups        = []string{"abdominals", "shoulders", "biceps", "triceps", "forearms", "quadriceps", "hamstrings", "calves", "glutes", "abductors", "adductors", "lats", "upper_back", "traps", "lower_back", "chest", "cardio", "neck", "full_body", "other"}
)

// NewExerciseTemplateResource is the custom exercise template resource
// (hevy_exercise_template). Its Go type is customExerciseResource so it does
// not clash with the data source's types.
func NewExerciseTemplateResource() resource.Resource { return &customExerciseResource{} }

type customExerciseResource struct{ resourceBase }

type customExerciseModel struct {
	ID                types.String `tfsdk:"id"`
	Title             types.String `tfsdk:"title"`
	ExerciseType      types.String `tfsdk:"exercise_type"`
	EquipmentCategory types.String `tfsdk:"equipment_category"`
	MuscleGroup       types.String `tfsdk:"muscle_group"`
	OtherMuscles      types.Set    `tfsdk:"other_muscles"`
	IsCustom          types.Bool   `tfsdk:"is_custom"`
}

func (*customExerciseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_exercise_template"
}

func (*customExerciseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A custom exercise (an exercise template you define yourself). Built-in exercises are read with the `hevy_exercise_template` data source.\n\n" +
			"~> **The Hevy API can neither edit nor delete a custom exercise.** Every attribute forces replacement (a new exercise is created and the old one is left behind in Hevy), " +
			"and `terraform destroy` only removes the exercise from state, with a warning. Delete leftovers in the Hevy app. Free accounts can have 7 custom exercises; the API refuses more.\n\n" +
			"Creating fails if an exercise with the same title (ignoring case) already exists on the account, because Hevy would happily make a confusing duplicate: " +
			"`terraform import` the existing custom exercise instead. " +
			"For the same reason, **changing any attribute other than the title also needs a new title** (the replaced exercise stays in Hevy under the old one).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The exercise template ID. Stored as a string whatever form the API returns it in.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The exercise title. Changing it replaces the exercise.",
				PlanModifiers:       replace,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"exercise_type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "What a set records: one of " + codeList(customExerciseTypes) +
					". It decides which fields a routine set may use (see `hevy_routine`). Changing it replaces the exercise.",
				PlanModifiers: replace,
				Validators:    []validator.String{stringvalidator.OneOf(customExerciseTypes...)},
			},
			"equipment_category": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The equipment: one of " + codeList(equipmentCategories) + ". Changing it replaces the exercise.",
				PlanModifiers:       replace,
				Validators:          []validator.String{stringvalidator.OneOf(equipmentCategories...)},
			},
			"muscle_group": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The primary muscle group: one of " + codeList(muscleGroups) + ". Changing it replaces the exercise.",
				PlanModifiers:       replace,
				Validators:          []validator.String{stringvalidator.OneOf(muscleGroups...)},
			},
			"other_muscles": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				MarkdownDescription: "Secondary muscle groups, from the same list as `muscle_group`. Defaults to none. Changing it replaces the exercise.",
				PlanModifiers:       []planmodifier.Set{setplanmodifier.RequiresReplace()},
				Validators:          []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf(muscleGroups...))},
			},
			"is_custom": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Always true for this resource.",
			},
		},
	}
}

// ModifyPlan refuses a replacement that keeps the title. Hevy can neither edit
// nor delete the old exercise and the create refuses a duplicate title, so
// such a replace would destroy (abandon) the old one in state and then fail,
// leaving the exercise untracked. Better to stop at plan time.
func (*customExerciseResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var state, plan customExerciseModel
	if resp.Diagnostics.Append(req.State.Get(ctx, &state)...); resp.Diagnostics.HasError() {
		return
	}
	if resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...); resp.Diagnostics.HasError() {
		return
	}
	if !plan.Title.Equal(state.Title) || plan.Title.IsUnknown() {
		return
	}
	for _, a := range []struct {
		name        string
		plan, state attr.Value
	}{
		{"exercise_type", plan.ExerciseType, state.ExerciseType}, {"equipment_category", plan.EquipmentCategory, state.EquipmentCategory},
		{"muscle_group", plan.MuscleGroup, state.MuscleGroup}, {"other_muscles", plan.OtherMuscles, state.OtherMuscles},
	} {
		if !a.plan.IsUnknown() && !a.plan.Equal(a.state) {
			resp.Diagnostics.AddAttributeError(path.Root(a.name), "Changing a custom exercise needs a new title",
				"Hevy cannot edit or delete custom exercises, so changing "+a.name+" means creating a new one, and Hevy exercises must have unique titles here. "+
					"Change title as well (the old exercise stays in Hevy; delete it in the app). Replacing it under the same title would fail after the old one was dropped from state.")
			return
		}
	}
}

func codeList(vals []string) string {
	q := make([]string, len(vals))
	for i, v := range vals {
		q[i] = "`" + v + "`"
	}
	return strings.Join(q, ", ")
}

func customExerciseFromAPI(t *hevy.Template) customExerciseModel {
	other := make([]attr.Value, 0, len(t.SecondaryMuscleGroups))
	for _, m := range t.SecondaryMuscleGroups {
		other = append(other, types.StringValue(m))
	}
	return customExerciseModel{
		ID: types.StringValue(t.ID), Title: types.StringValue(t.Title), ExerciseType: types.StringValue(t.Type),
		EquipmentCategory: types.StringValue(t.Equipment), MuscleGroup: types.StringValue(t.PrimaryMuscleGroup),
		OtherMuscles: types.SetValueMust(types.StringType, other), IsCustom: types.BoolValue(t.IsCustom),
	}
}

func (r *customExerciseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan customExerciseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	title := plan.Title.ValueString()

	// Hevy does not mind duplicates but a second "Bench Press" is never what
	// was meant. Look at the live list, not the cache.
	existing, err := r.client.ListExerciseTemplates(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to check for an existing exercise with this title", err.Error())
		return
	}
	for _, t := range existing {
		if !strings.EqualFold(strings.TrimSpace(t.Title), strings.TrimSpace(title)) {
			continue
		}
		if t.IsCustom {
			resp.Diagnostics.AddError("A custom exercise called "+fmt.Sprintf("%q", t.Title)+" already exists",
				"Hevy already has a custom exercise with this title (ID "+t.ID+"). To manage it with Terraform, import it instead of creating it:\n\n"+
					"    terraform import hevy_exercise_template.<name> "+t.ID+"\n\n"+
					"Custom exercises cannot be edited or deleted, so the configuration must match the existing one exactly. To change an exercise, give it a new title.")
		} else {
			resp.Diagnostics.AddError("A built-in exercise is already called "+fmt.Sprintf("%q", t.Title),
				"Hevy already has an exercise with this title (ID "+t.ID+"), so a custom one would be a confusing duplicate. Choose a different title, or use the built-in exercise through the hevy_exercise_template data source.")
		}
		return
	}

	var other []string
	resp.Diagnostics.Append(plan.OtherMuscles.ElementsAs(ctx, &other, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.client.CreateExerciseTemplate(ctx, hevy.CustomExercise{
		Title: title, ExerciseType: plan.ExerciseType.ValueString(), EquipmentCategory: plan.EquipmentCategory.ValueString(),
		MuscleGroup: plan.MuscleGroup.ValueString(), OtherMuscles: other,
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create custom exercise", err.Error())
		return
	}

	// The documented response is {"id": <integer>} where every other template
	// id is a string. If that id does not resolve, find the new exercise by
	// title in the live list and use its real id.
	got, err := r.client.GetExerciseTemplate(ctx, id)
	if errors.Is(err, hevy.ErrNotFound) {
		got = nil
		var all []hevy.Template
		if all, err = r.client.ListExerciseTemplates(ctx); err == nil {
			for _, t := range all {
				if t.IsCustom && strings.EqualFold(t.Title, title) {
					t := t
					got = &t
					break
				}
			}
			if got == nil {
				err = fmt.Errorf("no custom exercise titled %q in the list", title)
			}
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Created the custom exercise but could not find it again",
			"Hevy answered the create with ID "+id+". Look the exercise up in the Hevy app and import it (terraform import hevy_exercise_template.<name> <id>). Detail: "+err.Error())
		return
	}
	state := plan
	state.ID = types.StringValue(got.ID)
	state.IsCustom = types.BoolValue(true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *customExerciseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var state customExerciseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.client.GetExerciseTemplate(ctx, state.ID.ValueString())
	if errors.Is(err, hevy.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Unable to read custom exercise", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, customExerciseFromAPI(t))...)
}

// Update is never reached: every configurable attribute forces replacement.
func (*customExerciseResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Custom exercises cannot be updated",
		"The Hevy API has no way to update an exercise template. This is a provider bug: every attribute should have forced a replacement.")
}

func (*customExerciseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state customExerciseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// No API call: Hevy cannot delete exercise templates. Never pretend otherwise.
	resp.Diagnostics.AddWarning("Custom exercise was not deleted from Hevy",
		"The Hevy API cannot delete custom exercises. Exercise "+state.ID.ValueString()+" ("+state.Title.ValueString()+
			") has been removed from Terraform state but still exists in Hevy; delete it in the Hevy app if you no longer want it.")
}

func (r *customExerciseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	t, err := r.client.GetExerciseTemplate(ctx, req.ID)
	if errors.Is(err, hevy.ErrNotFound) {
		resp.Diagnostics.AddError("No such exercise", "Hevy has no exercise template with ID "+req.ID+".")
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Unable to read the exercise to import", err.Error())
		return
	}
	if !t.IsCustom {
		resp.Diagnostics.AddError("Not a custom exercise",
			fmt.Sprintf("%q (%s) is a built-in exercise. Only custom exercises can be managed; read built-in ones with the hevy_exercise_template data source.", t.Title, t.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
