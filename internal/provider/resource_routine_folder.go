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
	_ resource.Resource                = (*routineFolderResource)(nil)
	_ resource.ResourceWithConfigure   = (*routineFolderResource)(nil)
	_ resource.ResourceWithImportState = (*routineFolderResource)(nil)
)

func NewRoutineFolderResource() resource.Resource { return &routineFolderResource{} }

type routineFolderResource struct{ resourceBase }

type routineFolderModel struct {
	ID    types.String `tfsdk:"id"`
	Title types.String `tfsdk:"title"`
	Index types.Int64  `tfsdk:"index"`
}

func (*routineFolderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_routine_folder"
}

func (*routineFolderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A folder that groups routines in the Hevy app.\n\n" +
			"~> **The Hevy API can neither rename nor delete a folder.** Changing `title` replaces the folder (a new one is created and the old one is left behind in Hevy), " +
			"and `terraform destroy` only removes the folder from state, with a warning. Delete leftover folders in the Hevy app.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The folder ID. Hevy uses a number; it is stored as a string.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The folder title. Changing it replaces the folder.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"index": schema.Int64Attribute{
				Computed: true,
				MarkdownDescription: "The folder's position in the list. New folders are created at index 0 and push the others down, " +
					"so this changes whenever another folder is created. It is read-only and refreshed on every plan.",
			},
		},
	}
}

func routineFolderState(f *hevy.RoutineFolder) routineFolderModel {
	return routineFolderModel{ID: types.StringValue(f.ID), Title: types.StringValue(f.Title), Index: types.Int64Value(f.Index)}
}

func (r *routineFolderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var plan routineFolderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.client.CreateRoutineFolder(ctx, plan.Title.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to create routine folder", err.Error())
		return
	}
	state := routineFolderState(f)
	state.Title = plan.Title
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *routineFolderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	var state routineFolderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.client.GetRoutineFolder(ctx, state.ID.ValueString())
	if errors.Is(err, hevy.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Unable to read routine folder", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, routineFolderState(f))...)
}

// Update is never reached: the only configurable attribute, title, forces
// replacement. The framework still requires the method.
func (*routineFolderResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Routine folders cannot be updated",
		"The Hevy API has no way to update a routine folder. This is a provider bug: changing title should have replaced the folder.")
}

func (*routineFolderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state routineFolderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// No API call: Hevy cannot delete folders. Never pretend otherwise.
	resp.Diagnostics.AddWarning("Routine folder was not deleted from Hevy",
		"The Hevy API cannot delete routine folders. Folder "+state.ID.ValueString()+" ("+state.Title.ValueString()+
			") has been removed from Terraform state but still exists in Hevy; delete it in the Hevy app if you no longer want it.")
}

func (*routineFolderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
