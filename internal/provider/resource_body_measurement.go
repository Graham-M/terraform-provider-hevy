package provider

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.Resource                = (*bodyMeasurementResource)(nil)
	_ resource.ResourceWithConfigure   = (*bodyMeasurementResource)(nil)
	_ resource.ResourceWithImportState = (*bodyMeasurementResource)(nil)
)

func NewBodyMeasurementResource() resource.Resource { return &bodyMeasurementResource{} }

type bodyMeasurementResource struct{ resourceBase }

type bodyMeasurementModel struct {
	Date           types.String  `tfsdk:"date"`
	WeightKg       types.Float64 `tfsdk:"weight_kg"`
	LeanMassKg     types.Float64 `tfsdk:"lean_mass_kg"`
	FatPercent     types.Float64 `tfsdk:"fat_percent"`
	NeckCm         types.Float64 `tfsdk:"neck_cm"`
	ShoulderCm     types.Float64 `tfsdk:"shoulder_cm"`
	ChestCm        types.Float64 `tfsdk:"chest_cm"`
	LeftBicepCm    types.Float64 `tfsdk:"left_bicep_cm"`
	RightBicepCm   types.Float64 `tfsdk:"right_bicep_cm"`
	LeftForearmCm  types.Float64 `tfsdk:"left_forearm_cm"`
	RightForearmCm types.Float64 `tfsdk:"right_forearm_cm"`
	Abdomen        types.Float64 `tfsdk:"abdomen"`
	Waist          types.Float64 `tfsdk:"waist"`
	Hips           types.Float64 `tfsdk:"hips"`
	LeftThigh      types.Float64 `tfsdk:"left_thigh"`
	RightThigh     types.Float64 `tfsdk:"right_thigh"`
	LeftCalf       types.Float64 `tfsdk:"left_calf"`
	RightCalf      types.Float64 `tfsdk:"right_calf"`
	PictureURL     types.String  `tfsdk:"picture_url"`
}

// measurementFields lists every measurement attribute once (name, API
// description, pointer into the model and into the client struct), so the
// schema and the conversions cannot drift apart.
type measurementField struct {
	name, desc string
	model      func(*bodyMeasurementModel) *types.Float64
	api        func(*hevy.BodyMeasurement) **float64
}

var measurementFields = []measurementField{
	{"weight_kg", "Body weight in kilograms.", func(m *bodyMeasurementModel) *types.Float64 { return &m.WeightKg }, func(m *hevy.BodyMeasurement) **float64 { return &m.WeightKg }},
	{"lean_mass_kg", "Lean mass in kilograms.", func(m *bodyMeasurementModel) *types.Float64 { return &m.LeanMassKg }, func(m *hevy.BodyMeasurement) **float64 { return &m.LeanMassKg }},
	{"fat_percent", "Body fat percentage.", func(m *bodyMeasurementModel) *types.Float64 { return &m.FatPercent }, func(m *hevy.BodyMeasurement) **float64 { return &m.FatPercent }},
	{"neck_cm", "Neck circumference in centimetres.", func(m *bodyMeasurementModel) *types.Float64 { return &m.NeckCm }, func(m *hevy.BodyMeasurement) **float64 { return &m.NeckCm }},
	{"shoulder_cm", "Shoulder circumference in centimetres.", func(m *bodyMeasurementModel) *types.Float64 { return &m.ShoulderCm }, func(m *hevy.BodyMeasurement) **float64 { return &m.ShoulderCm }},
	{"chest_cm", "Chest circumference in centimetres.", func(m *bodyMeasurementModel) *types.Float64 { return &m.ChestCm }, func(m *hevy.BodyMeasurement) **float64 { return &m.ChestCm }},
	{"left_bicep_cm", "Left bicep circumference in centimetres.", func(m *bodyMeasurementModel) *types.Float64 { return &m.LeftBicepCm }, func(m *hevy.BodyMeasurement) **float64 { return &m.LeftBicepCm }},
	{"right_bicep_cm", "Right bicep circumference in centimetres.", func(m *bodyMeasurementModel) *types.Float64 { return &m.RightBicepCm }, func(m *hevy.BodyMeasurement) **float64 { return &m.RightBicepCm }},
	{"left_forearm_cm", "Left forearm circumference in centimetres.", func(m *bodyMeasurementModel) *types.Float64 { return &m.LeftForearmCm }, func(m *hevy.BodyMeasurement) **float64 { return &m.LeftForearmCm }},
	{"right_forearm_cm", "Right forearm circumference in centimetres.", func(m *bodyMeasurementModel) *types.Float64 { return &m.RightForearmCm }, func(m *hevy.BodyMeasurement) **float64 { return &m.RightForearmCm }},
	{"abdomen", "Abdomen circumference (the Hevy API does not state the unit).", func(m *bodyMeasurementModel) *types.Float64 { return &m.Abdomen }, func(m *hevy.BodyMeasurement) **float64 { return &m.Abdomen }},
	{"waist", "Waist circumference (the Hevy API does not state the unit).", func(m *bodyMeasurementModel) *types.Float64 { return &m.Waist }, func(m *hevy.BodyMeasurement) **float64 { return &m.Waist }},
	{"hips", "Hip circumference (the Hevy API does not state the unit).", func(m *bodyMeasurementModel) *types.Float64 { return &m.Hips }, func(m *hevy.BodyMeasurement) **float64 { return &m.Hips }},
	{"left_thigh", "Left thigh circumference (the Hevy API does not state the unit).", func(m *bodyMeasurementModel) *types.Float64 { return &m.LeftThigh }, func(m *hevy.BodyMeasurement) **float64 { return &m.LeftThigh }},
	{"right_thigh", "Right thigh circumference (the Hevy API does not state the unit).", func(m *bodyMeasurementModel) *types.Float64 { return &m.RightThigh }, func(m *hevy.BodyMeasurement) **float64 { return &m.RightThigh }},
	{"left_calf", "Left calf circumference (the Hevy API does not state the unit).", func(m *bodyMeasurementModel) *types.Float64 { return &m.LeftCalf }, func(m *hevy.BodyMeasurement) **float64 { return &m.LeftCalf }},
	{"right_calf", "Right calf circumference (the Hevy API does not state the unit).", func(m *bodyMeasurementModel) *types.Float64 { return &m.RightCalf }, func(m *hevy.BodyMeasurement) **float64 { return &m.RightCalf }},
}

func (*bodyMeasurementResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_body_measurement"
}

func (*bodyMeasurementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"date": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The date of the measurement, `YYYY-MM-DD`. Hevy keeps one entry per date. Changing it replaces the entry.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			Validators: []validator.String{
				stringvalidator.RegexMatches(regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`), "must be a date written YYYY-MM-DD"),
				dateValidator{},
			},
		},
		"picture_url": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The URL of the entry's progress picture, if any. Read-only: this provider does not upload pictures.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
	for _, f := range measurementFields {
		attrs[f.name] = schema.Float64Attribute{Optional: true, MarkdownDescription: f.desc + " Leave unset for no value."}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "One day's body measurements.\n\n" +
			"~> **The Hevy API cannot delete a body measurement.** `terraform destroy` only removes the entry from state, with a warning; the entry stays in Hevy.\n\n" +
			"Hevy allows one entry per date. Creating an entry for a date that already has one fails: `terraform import` it instead. " +
			"An update overwrites the whole entry, so a field you remove from the configuration is set to null in Hevy.",
		Attributes: attrs,
	}
}

type dateValidator struct{}

func (dateValidator) Description(context.Context) string             { return "must be a real calendar date" }
func (v dateValidator) MarkdownDescription(c context.Context) string { return v.Description(c) }
func (dateValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.DateOnly, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid date", req.ConfigValue.ValueString()+" is not a real calendar date (use YYYY-MM-DD)")
	}
}

func (m *bodyMeasurementModel) toAPI() hevy.BodyMeasurement {
	out := hevy.BodyMeasurement{Date: m.Date.ValueString()}
	for _, f := range measurementFields {
		if v := f.model(m); !v.IsNull() && !v.IsUnknown() {
			x := v.ValueFloat64()
			*f.api(&out) = &x
		}
	}
	return out
}

func bodyMeasurementFromAPI(a *hevy.BodyMeasurement) bodyMeasurementModel {
	m := bodyMeasurementModel{Date: types.StringValue(a.Date), PictureURL: types.StringNull()}
	if a.PictureURL != "" {
		m.PictureURL = types.StringValue(a.PictureURL)
	}
	for _, f := range measurementFields {
		if p := *f.api(a); p != nil {
			*f.model(&m) = types.Float64Value(*p)
		} else {
			*f.model(&m) = types.Float64Null()
		}
	}
	return m
}

func (r *bodyMeasurementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan bodyMeasurementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	date := plan.Date.ValueString()
	if err := r.client.CreateBodyMeasurement(ctx, plan.toAPI()); err != nil {
		var ae *hevy.APIError
		if errors.As(err, &ae) && ae.StatusCode == http.StatusConflict {
			resp.Diagnostics.AddError("A body measurement already exists for "+date,
				"Hevy keeps one entry per date and already has one for "+date+". To manage it with Terraform, import it instead of creating it:\n\n"+
					"    terraform import hevy_body_measurement.<name> "+date+"\n\n"+
					"The next apply then overwrites it with your configuration.")
			return
		}
		resp.Diagnostics.AddError("Unable to create body measurement", err.Error())
		return
	}
	// POST has an empty body: read the entry back for picture_url, but keep
	// the planned values so the result is exactly what was configured.
	got, err := r.client.GetBodyMeasurement(ctx, date)
	if err != nil {
		resp.Diagnostics.AddError("Created the body measurement but could not read it back", err.Error())
		return
	}
	state := plan
	state.PictureURL = bodyMeasurementFromAPI(got).PictureURL
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *bodyMeasurementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var state bodyMeasurementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.GetBodyMeasurement(ctx, state.Date.ValueString())
	if errors.Is(err, hevy.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Unable to read body measurement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, bodyMeasurementFromAPI(got))...)
}

func (r *bodyMeasurementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan bodyMeasurementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// PUT overwrites every field, so the full object is always sent.
	if err := r.client.UpdateBodyMeasurement(ctx, plan.toAPI()); err != nil {
		resp.Diagnostics.AddError("Unable to update body measurement", err.Error())
		return
	}
	got, err := r.client.GetBodyMeasurement(ctx, plan.Date.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Updated the body measurement but could not read it back", err.Error())
		return
	}
	state := plan
	state.PictureURL = bodyMeasurementFromAPI(got).PictureURL
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (*bodyMeasurementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bodyMeasurementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// No API call: Hevy cannot delete body measurements. Never pretend otherwise.
	resp.Diagnostics.AddWarning("Body measurement was not deleted from Hevy",
		"The Hevy API cannot delete body measurements. The entry for "+state.Date.ValueString()+
			" has been removed from Terraform state but still exists in Hevy; delete it in the Hevy app if you no longer want it.")
}

func (*bodyMeasurementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := time.Parse(time.DateOnly, req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", "Import a body measurement by its date, written YYYY-MM-DD, for example 2026-01-31. Got "+req.ID+".")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("date"), req.ID)...)
}
