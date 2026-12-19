package provider

import (
	"context"
	"errors"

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
	_ resource.Resource                = (*pinnedNoteResource)(nil)
	_ resource.ResourceWithConfigure   = (*pinnedNoteResource)(nil)
	_ resource.ResourceWithImportState = (*pinnedNoteResource)(nil)
)

func NewPinnedNoteResource() resource.Resource { return &pinnedNoteResource{} }

type pinnedNoteResource struct{ resourceBase }

type pinnedNoteModel struct {
	ID                 types.String `tfsdk:"id"`
	ExerciseTemplateID types.String `tfsdk:"exercise_template_id"`
	Content            types.String `tfsdk:"content"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

func (*pinnedNoteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pinned_note"
}

func (*pinnedNoteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A note pinned to an exercise template. Hevy shows it on that exercise in workouts, routines and the exercise details.\n\n" +
			"Pinned notes are the one Hevy object with full create, update and delete support. " +
			"The API has no way to read a single note, so refreshing lists all of the account's pinned notes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The pinned note ID (a UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"exercise_template_id": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "The ID of the exercise template (built-in or custom) the note is pinned to. " +
					"Changing it replaces the note.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"content": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The text of the note, 1 to 10,000 characters.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 10000)},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "ISO 8601 timestamp of when the note was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func pinnedNoteState(n *hevy.PinnedNote) pinnedNoteModel {
	m := pinnedNoteModel{
		ID:                 types.StringValue(n.ID),
		ExerciseTemplateID: types.StringValue(n.ExerciseTemplateID),
		Content:            types.StringValue(n.Content),
		CreatedAt:          types.StringNull(),
	}
	if n.CreatedAt != "" {
		m.CreatedAt = types.StringValue(n.CreatedAt)
	}
	return m
}

func (r *pinnedNoteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan pinnedNoteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, err := r.client.CreatePinnedNote(ctx, plan.ExerciseTemplateID.ValueString(), plan.Content.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to create pinned note", err.Error())
		return
	}
	state := pinnedNoteState(n)
	// The configured values are authoritative for the plan; keep them as
	// written so a normalising API cannot cause "inconsistent result" errors.
	state.ExerciseTemplateID = plan.ExerciseTemplateID
	state.Content = plan.Content
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *pinnedNoteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var state pinnedNoteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, err := r.client.GetPinnedNote(ctx, state.ID.ValueString())
	if errors.Is(err, hevy.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Unable to read pinned note", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, pinnedNoteState(n))...)
}

func (r *pinnedNoteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan, state pinnedNoteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, err := r.client.UpdatePinnedNote(ctx, state.ID.ValueString(), plan.Content.ValueString())
	if errors.Is(err, hevy.ErrNotFound) {
		resp.Diagnostics.AddError("Pinned note no longer exists",
			"Hevy reports that pinned note "+state.ID.ValueString()+" does not exist any more. Run terraform refresh (or plan) to drop it from state; the next apply will create it again.")
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Unable to update pinned note", err.Error())
		return
	}
	next := pinnedNoteState(n)
	next.ExerciseTemplateID = plan.ExerciseTemplateID
	next.Content = plan.Content
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

func (r *pinnedNoteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var state pinnedNoteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Already gone is the outcome we wanted.
	if err := r.client.DeletePinnedNote(ctx, state.ID.ValueString()); err != nil && !errors.Is(err, hevy.ErrNotFound) {
		resp.Diagnostics.AddError("Unable to delete pinned note", err.Error())
	}
}

func (*pinnedNoteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
