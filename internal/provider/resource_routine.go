package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

var (
	_ resource.Resource                = (*routineResource)(nil)
	_ resource.ResourceWithConfigure   = (*routineResource)(nil)
	_ resource.ResourceWithImportState = (*routineResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*routineResource)(nil)
)

// DestroyedPrefix is put in front of a routine's title when it is "destroyed".
const DestroyedPrefix = "[destroyed] "

// maxNoteLength is the documented limit of a pinned note, in characters.
const maxNoteLength = 10000

func NewRoutineResource() resource.Resource { return &routineResource{} }

type routineResource struct{ resourceBase }

type routineModel struct {
	ID       types.String    `tfsdk:"id"`
	Title    types.String    `tfsdk:"title"`
	FolderID types.String    `tfsdk:"folder_id"`
	Notes    types.String    `tfsdk:"notes"`
	Exercise []exerciseModel `tfsdk:"exercise"`
}

type exerciseModel struct {
	TemplateID  types.String `tfsdk:"exercise_template_id"`
	SupersetID  types.Int64  `tfsdk:"superset_id"`
	RestSeconds types.Int64  `tfsdk:"rest_seconds"`
	Notes       types.String `tfsdk:"notes"`
	Set         []setModel   `tfsdk:"set"`
}

type setModel struct {
	Type            types.String  `tfsdk:"type"`
	WeightKg        types.Float64 `tfsdk:"weight_kg"`
	Reps            types.Int64   `tfsdk:"reps"`
	DistanceMeters  types.Int64   `tfsdk:"distance_meters"`
	DurationSeconds types.Int64   `tfsdk:"duration_seconds"`
	CustomMetric    types.Float64 `tfsdk:"custom_metric"`
	RepRange        types.Object  `tfsdk:"rep_range"`
}

var repRangeAttrTypes = map[string]attr.Type{"start": types.Int64Type, "end": types.Int64Type}

func (*routineResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_routine"
}

func (*routineResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonNeg := func() []validator.Int64 { return []validator.Int64{int64validator.AtLeast(0)} }
	resp.Schema = schema.Schema{
		MarkdownDescription: "A workout routine in the Hevy app: an ordered list of exercises, each with an ordered list of sets.\n\n" +
			"~> **The Hevy API cannot delete routines.** What `terraform destroy` does is set by the provider's `destroy_mode`: " +
			"`rename` (the default) renames the routine with a `" + strings.TrimSpace(DestroyedPrefix) + "` prefix, `abandon` only removes it from state. " +
			"Either way a warning is shown and the routine stays in your Hevy account until you delete it in the app.\n\n" +
			"If you delete a managed routine in the Hevy app, the next plan notices it is gone and apply creates it again with a new ID.\n\n" +
			"Sets are checked against the exercise type at plan time, see Plan-time validation below.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The routine ID (a UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The routine title.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"folder_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "The ID of the folder to put the routine in, for example `hevy_routine_folder.x.id`. " +
					"Leave unset for the default \"My Routines\" folder. Changing it moves the routine in place.",
				Validators: []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^[0-9]+$`), "must be a folder ID (a whole number)")},
			},
			"notes": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Notes for the routine.",
			},
		},
		Blocks: map[string]schema.Block{
			"exercise": schema.ListNestedBlock{
				MarkdownDescription: "An exercise in the routine. Exercises are performed in the order written; at least one is required.",
				Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"exercise_template_id": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "The exercise template ID, usually from `data.hevy_exercise_template.x.id`.",
							Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"superset_id": schema.Int64Attribute{
							Optional:            true,
							MarkdownDescription: "Exercises with the same superset ID form a superset. Unset for no superset.",
							Validators:          nonNeg(),
						},
						"rest_seconds": schema.Int64Attribute{
							Optional:            true,
							MarkdownDescription: "Rest time between sets, in seconds.",
							Validators:          nonNeg(),
						},
						"notes": schema.StringAttribute{
							Optional:            true,
							MarkdownDescription: "Notes for the exercise (sent as a single pinned note, at most 10,000 characters).",
							Validators:          []validator.String{stringvalidator.LengthAtMost(maxNoteLength)},
						},
					},
					Blocks: map[string]schema.Block{
						"set": schema.ListNestedBlock{
							MarkdownDescription: "A set. Sets are performed in the order written; at least one is required. Which of the value fields apply depends on the exercise type, see Plan-time validation below.",
							Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"type": schema.StringAttribute{
										Required:            true,
										MarkdownDescription: "The set type: `warmup`, `normal`, `failure` or `dropset`.",
										Validators:          []validator.String{stringvalidator.OneOf("warmup", "normal", "failure", "dropset")},
									},
									"weight_kg": schema.Float64Attribute{
										Optional:            true,
										MarkdownDescription: "Weight in kilograms (for assisted exercises, the assistance).",
										Validators:          []validator.Float64{float64validator.AtLeast(0)},
									},
									"reps": schema.Int64Attribute{
										Optional:            true,
										MarkdownDescription: "Number of repetitions.",
										Validators:          nonNeg(),
									},
									"distance_meters": schema.Int64Attribute{
										Optional:            true,
										MarkdownDescription: "Distance in meters.",
										Validators:          nonNeg(),
									},
									"duration_seconds": schema.Int64Attribute{
										Optional:            true,
										MarkdownDescription: "Duration in seconds.",
										Validators:          nonNeg(),
									},
									"custom_metric": schema.Float64Attribute{
										Optional:            true,
										MarkdownDescription: "A custom metric: floors or steps, for the stair machine exercise types.",
										Validators:          []validator.Float64{float64validator.AtLeast(0)},
									},
								},
								Blocks: map[string]schema.Block{
									"rep_range": schema.SingleNestedBlock{
										MarkdownDescription: "A target range of repetitions, shown in the app instead of a single number.",
										Attributes: map[string]schema.Attribute{
											"start": schema.Int64Attribute{Optional: true, MarkdownDescription: "Lowest target repetitions (required when the block is present).", Validators: []validator.Int64{int64validator.AtLeast(1)}},
											"end":   schema.Int64Attribute{Optional: true, MarkdownDescription: "Highest target repetitions (required when the block is present).", Validators: []validator.Int64{int64validator.AtLeast(1)}},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

// ---- model <-> API ----

func i64p(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	x := v.ValueInt64()
	return &x
}

func f64p(v types.Float64) *float64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	x := v.ValueFloat64()
	return &x
}

// repRangeValues unpacks a rep_range. set is false when the block is absent:
// Terraform may present an absent single block as null or as an object whose
// attributes are all null, and both mean "no rep_range".
func repRangeValues(o types.Object) (start, end types.Int64, set bool) {
	if o.IsNull() || o.IsUnknown() {
		return types.Int64Null(), types.Int64Null(), false
	}
	a := o.Attributes()
	start, _ = a["start"].(types.Int64)
	end, _ = a["end"].(types.Int64)
	return start, end, !(start.IsNull() && end.IsNull())
}

func repRangePresence(o types.Object) presence {
	if o.IsUnknown() {
		return unknownValue
	}
	if _, _, set := repRangeValues(o); set {
		return present
	}
	return absent
}

// toAPI converts a (fully known) model to an API routine.
func (m routineModel) toAPI() (hevy.Routine, error) {
	r := hevy.Routine{Title: m.Title.ValueString()}
	if !m.FolderID.IsNull() && !m.FolderID.IsUnknown() {
		id, err := strconv.ParseInt(m.FolderID.ValueString(), 10, 64)
		if err != nil {
			return r, fmt.Errorf("folder_id %q is not a whole number", m.FolderID.ValueString())
		}
		r.FolderID = &id
	}
	if !m.Notes.IsNull() && !m.Notes.IsUnknown() {
		n := m.Notes.ValueString()
		r.Notes = &n
	}
	for _, e := range m.Exercise {
		he := hevy.RoutineExercise{
			TemplateID: e.TemplateID.ValueString(), SupersetID: i64p(e.SupersetID), RestSeconds: i64p(e.RestSeconds),
			Notes: e.Notes.ValueString(),
		}
		for _, s := range e.Set {
			hs := hevy.RoutineSet{
				Type: s.Type.ValueString(), WeightKg: f64p(s.WeightKg), Reps: i64p(s.Reps), DistanceMeters: i64p(s.DistanceMeters),
				DurationSeconds: i64p(s.DurationSeconds), CustomMetric: f64p(s.CustomMetric),
			}
			if start, end, ok := repRangeValues(s.RepRange); ok {
				hs.RepRange = &hevy.RepRange{Start: i64p(start), End: i64p(end)}
			}
			he.Sets = append(he.Sets, hs)
		}
		r.Exercises = append(r.Exercises, he)
	}
	return r, nil
}

// The API returns "not set" in several spellings (null, 0, "", {0,0}). These
// helpers turn a response value into the state value, keeping the prior
// (planned or stored) value whenever it means the same thing, so that an
// unchanged routine never produces a diff.

func normFloat(api *float64, prior types.Float64) types.Float64 {
	switch {
	case api == nil:
		if !prior.IsNull() && !prior.IsUnknown() && prior.ValueFloat64() == 0 {
			return prior
		}
		return types.Float64Null()
	case *api == 0 && (prior.IsNull() || prior.IsUnknown()):
		return types.Float64Null()
	}
	return types.Float64Value(*api)
}

func normInt(api *int64, prior types.Int64) types.Int64 {
	switch {
	case api == nil:
		if !prior.IsNull() && !prior.IsUnknown() && prior.ValueInt64() == 0 {
			return prior
		}
		return types.Int64Null()
	case *api == 0 && (prior.IsNull() || prior.IsUnknown()):
		return types.Int64Null()
	}
	return types.Int64Value(*api)
}

func normString(api string, prior types.String) types.String {
	if api == "" {
		if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
			return prior
		}
		return types.StringNull()
	}
	return types.StringValue(api)
}

func normRepRange(api *hevy.RepRange) types.Object {
	zero := func(p *int64) bool { return p == nil || *p == 0 }
	if api == nil || (zero(api.Start) && zero(api.End)) {
		return types.ObjectNull(repRangeAttrTypes)
	}
	return types.ObjectValueMust(repRangeAttrTypes, map[string]attr.Value{
		"start": intOrNull(api.Start), "end": intOrNull(api.End),
	})
}

func intOrNull(p *int64) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*p)
}

// fromAPI builds the state for a routine from an API response. prior is the
// last known model (zero value on import); the config-only parts that the API
// does not return are carried over from it.
func fromAPI(r *hevy.Routine, prior routineModel) routineModel {
	m := routineModel{ID: types.StringValue(r.ID), Title: types.StringValue(r.Title), FolderID: types.StringNull(), Notes: prior.Notes}
	if r.FolderID != nil {
		m.FolderID = types.StringValue(strconv.FormatInt(*r.FolderID, 10))
	}
	if r.Notes != nil {
		m.Notes = normString(*r.Notes, prior.Notes)
	}
	for i, e := range r.Exercises {
		var pe exerciseModel
		if i < len(prior.Exercise) {
			pe = prior.Exercise[i]
		}
		me := exerciseModel{
			TemplateID:  types.StringValue(e.TemplateID),
			SupersetID:  intOrNull(e.SupersetID),
			RestSeconds: normInt(e.RestSeconds, pe.RestSeconds),
			Notes:       normString(e.Notes, pe.Notes),
		}
		for j, s := range e.Sets {
			var ps setModel
			if j < len(pe.Set) {
				ps = pe.Set[j]
			}
			me.Set = append(me.Set, setModel{
				Type:            types.StringValue(s.Type),
				WeightKg:        normFloat(s.WeightKg, ps.WeightKg),
				Reps:            normInt(s.Reps, ps.Reps),
				DistanceMeters:  normInt(s.DistanceMeters, ps.DistanceMeters),
				DurationSeconds: normInt(s.DurationSeconds, ps.DurationSeconds),
				CustomMetric:    normFloat(s.CustomMetric, ps.CustomMetric),
				RepRange:        normRepRange(s.RepRange),
			})
		}
		m.Exercise = append(m.Exercise, me)
	}
	return m
}

// ---- plan-time validation ----

func (r *routineResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return // destroy, or provider not configured yet
	}
	var plan routineModel
	// A list whose length is not known yet cannot be decoded: nothing to check.
	if d := req.Plan.Get(ctx, &plan); d.HasError() {
		return
	}
	title := "(title not known yet)"
	if !plan.Title.IsUnknown() {
		title = plan.Title.ValueString()
	}
	// Block counts are checked here as well as by validators: an absent block
	// is not reliably seen by a list validator.
	if len(plan.Exercise) == 0 {
		resp.Diagnostics.AddError("Missing exercise", fmt.Sprintf("Routine %q needs at least one exercise block.", title))
	}
	var templates *hevy.Templates
	for i, e := range plan.Exercise {
		epath := path.Root("exercise").AtListIndex(i)
		if len(e.Set) == 0 {
			resp.Diagnostics.AddAttributeError(epath, "Missing set", fmt.Sprintf("Routine %q, exercise %d: needs at least one set block.", title, i+1))
		}
		if e.TemplateID.IsUnknown() || e.TemplateID.IsNull() {
			continue
		}
		id := e.TemplateID.ValueString()
		var tmpl hevy.Template
		var found bool
		if templates == nil {
			var err error
			if templates, err = r.client.Templates(ctx); err != nil {
				resp.Diagnostics.AddWarning("Exercise types not checked", "Could not load the exercise templates to validate routine \""+title+"\": "+err.Error())
				return
			}
		}
		if tmpl, found = templates.ByID(id); !found {
			// The cache may predate a template created since: ask for it by id.
			t, err := r.client.GetExerciseTemplate(ctx, id)
			switch {
			case err == nil:
				tmpl, found = *t, true
			case !errors.Is(err, hevy.ErrNotFound):
				resp.Diagnostics.AddWarning("Exercise template not checked", fmt.Sprintf("Could not look up exercise template %q for routine %q: %s", id, title, err))
				continue
			}
		}
		if !found {
			resp.Diagnostics.AddAttributeError(epath.AtName("exercise_template_id"), "Unknown exercise template",
				fmt.Sprintf("Routine %q, exercise %d: there is no exercise template with ID %q. Look it up with the hevy_exercise_template data source (by title) rather than writing the ID by hand.", title, i+1, id))
			continue
		}
		where := fmt.Sprintf("Routine %q, exercise %d (%q, type %q)", title, i+1, tmpl.Title, tmpl.Type)
		if _, known := exerciseTypeRules[tmpl.Type]; !known {
			resp.Diagnostics.AddAttributeWarning(epath.AtName("exercise_template_id"), "Exercise type not checked",
				fmt.Sprintf("%s has an exercise type this provider has no rules for, so its sets are not checked.", where))
			continue
		}
		for j, s := range e.Set {
			spath := epath.AtName("set").AtListIndex(j)
			problems, _ := checkSet(tmpl.Type, setPresence{
				weight: presenceOf(s.WeightKg), reps: presenceOf(s.Reps), distance: presenceOf(s.DistanceMeters),
				duration: presenceOf(s.DurationSeconds), custom: presenceOf(s.CustomMetric), repRange: repRangePresence(s.RepRange),
			})
			for _, p := range problems {
				resp.Diagnostics.AddAttributeError(spath, "Set does not fit the exercise type", fmt.Sprintf("%s, set %d: %s.", where, j+1, p))
			}
			if start, end, ok := repRangeValues(s.RepRange); ok && (start.IsNull() != end.IsNull()) {
				resp.Diagnostics.AddAttributeError(spath.AtName("rep_range"), "Incomplete rep_range",
					fmt.Sprintf("%s, set %d: rep_range needs both start and end.", where, j+1))
			} else if ok && !start.IsUnknown() && !end.IsUnknown() && !start.IsNull() && !end.IsNull() && end.ValueInt64() < start.ValueInt64() {
				resp.Diagnostics.AddAttributeError(spath.AtName("rep_range"), "Invalid rep_range",
					fmt.Sprintf("%s, set %d: rep_range end (%d) is below start (%d).", where, j+1, end.ValueInt64(), start.ValueInt64()))
			}
		}
	}
}

// ---- CRUD ----

func (r *routineResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan routineModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, err := plan.toAPI()
	if err != nil {
		resp.Diagnostics.AddError("Invalid routine", err.Error())
		return
	}
	created, err := r.client.CreateRoutine(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create routine", err.Error())
		return
	}
	// State is the plan, plus the new id: Terraform requires the applied
	// state to equal the plan, and the next Read reconciles with Hevy.
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *routineResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var state routineModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.GetRoutine(ctx, state.ID.ValueString())
	if errors.Is(err, hevy.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Unable to read routine", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, fromAPI(got, state))...)
}

func (r *routineResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan, state routineModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, err := plan.toAPI()
	if err != nil {
		resp.Diagnostics.AddError("Invalid routine", err.Error())
		return
	}
	// PUT replaces the routine: the full desired exercise list is sent.
	if _, err := r.client.UpdateRoutine(ctx, state.ID.ValueString(), in); err != nil {
		if errors.Is(err, hevy.ErrNotFound) {
			resp.Diagnostics.AddError("Routine no longer exists",
				"Routine "+state.ID.ValueString()+" was not found in Hevy (deleted in the app?). Run terraform apply again to recreate it.")
			return
		}
		resp.Diagnostics.AddError("Unable to update routine", err.Error())
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *routineResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state routineModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, title := state.ID.ValueString(), state.Title.ValueString()
	if r.destroyMode == DestroyModeAbandon {
		resp.Diagnostics.AddWarning("Routine was not deleted from Hevy",
			fmt.Sprintf("The Hevy API cannot delete routines. Routine %s (%q) has been removed from Terraform state but still exists in Hevy; delete it in the Hevy app if you no longer want it.", id, title))
		return
	}
	// rename (the default)
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	if !strings.HasPrefix(title, DestroyedPrefix) {
		in, err := state.toAPI()
		if err != nil {
			resp.Diagnostics.AddError("Unable to rename routine", err.Error())
			return
		}
		in.Title = DestroyedPrefix + title
		if _, err := r.client.UpdateRoutine(ctx, id, in); errors.Is(err, hevy.ErrNotFound) {
			resp.Diagnostics.AddWarning("Routine was already gone", fmt.Sprintf("Routine %s (%q) no longer exists in Hevy, so there was nothing to rename.", id, title))
			return
		} else if err != nil {
			resp.Diagnostics.AddError("Unable to rename routine", err.Error())
			return
		}
	}
	resp.Diagnostics.AddWarning("Routine was renamed, not deleted",
		"Hevy doesn't let you delete leg day. It has been renamed. You may skip it at your own risk.\n\n"+
			fmt.Sprintf("Routine %s is now titled %q in Hevy and has been removed from Terraform state. To remove it completely, delete it in the Hevy app.", id, DestroyedPrefix+strings.TrimPrefix(title, DestroyedPrefix)))
}

func (*routineResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
