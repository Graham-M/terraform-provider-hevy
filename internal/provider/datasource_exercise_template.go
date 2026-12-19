package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

var (
	_ datasource.DataSource                     = (*exerciseTemplateDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*exerciseTemplateDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*exerciseTemplateDataSource)(nil)
)

func NewExerciseTemplateDataSource() datasource.DataSource { return &exerciseTemplateDataSource{} }

type exerciseTemplateDataSource struct{ dataSourceBase }

// exerciseTemplateModel is shared by the single and list data sources.
type exerciseTemplateModel struct {
	ID                    types.String `tfsdk:"id"`
	Title                 types.String `tfsdk:"title"`
	Type                  types.String `tfsdk:"type"`
	PrimaryMuscleGroup    types.String `tfsdk:"primary_muscle_group"`
	SecondaryMuscleGroups types.List   `tfsdk:"secondary_muscle_groups"`
	Equipment             types.String `tfsdk:"equipment"`
	IsCustom              types.Bool   `tfsdk:"is_custom"`
	ThumbnailURL          types.String `tfsdk:"thumbnail_url"`
}

// templateObjectType is the object type of one list element.
var templateObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":                      types.StringType,
	"title":                   types.StringType,
	"type":                    types.StringType,
	"primary_muscle_group":    types.StringType,
	"secondary_muscle_groups": types.ListType{ElemType: types.StringType},
	"equipment":               types.StringType,
	"is_custom":               types.BoolType,
	"thumbnail_url":           types.StringType,
}}

func templateModel(t hevy.Template) (exerciseTemplateModel, diag.Diagnostics) {
	secondary, diags := types.ListValueFrom(context.Background(), types.StringType, t.SecondaryMuscleGroups)
	m := exerciseTemplateModel{
		ID:                    types.StringValue(t.ID),
		Title:                 types.StringValue(t.Title),
		Type:                  types.StringValue(t.Type),
		PrimaryMuscleGroup:    types.StringValue(t.PrimaryMuscleGroup),
		SecondaryMuscleGroups: secondary,
		Equipment:             types.StringValue(t.Equipment),
		IsCustom:              types.BoolValue(t.IsCustom),
		ThumbnailURL:          types.StringNull(),
	}
	if t.ThumbnailURL != "" {
		m.ThumbnailURL = types.StringValue(t.ThumbnailURL)
	}
	return m, diags
}

// computedTemplateAttributes are the read-only attributes both data sources return.
func computedTemplateAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"type":                    schema.StringAttribute{Computed: true, MarkdownDescription: "The exercise type, e.g. `weight_reps`, `reps_only`, `duration`. Decides which set fields apply."},
		"primary_muscle_group":    schema.StringAttribute{Computed: true, MarkdownDescription: "The primary muscle group."},
		"secondary_muscle_groups": schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The secondary muscle groups."},
		"equipment":               schema.StringAttribute{Computed: true, MarkdownDescription: "The equipment category."},
		"is_custom":               schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether this is a custom exercise (as opposed to one of Hevy's built-in ones)."},
		"thumbnail_url":           schema.StringAttribute{Computed: true, MarkdownDescription: "URL of the thumbnail image, or null if there is none."},
	}
}

func (*exerciseTemplateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_exercise_template"
}

func (*exerciseTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := computedTemplateAttributes()
	attrs["id"] = schema.StringAttribute{
		Optional: true, Computed: true,
		MarkdownDescription: "The exercise template ID. Set exactly one of `id` or `title`.",
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	attrs["title"] = schema.StringAttribute{
		Optional: true, Computed: true,
		MarkdownDescription: "The exercise title, matched exactly but ignoring case, e.g. `bench press (barbell)`. " +
			"The lookup fails if no template or more than one template has this title. Set exactly one of `id` or `title`.",
		Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up one exercise template (built-in or custom) by `id` or by exact, case-insensitive `title`.\n\n" +
			"A title lookup that finds nothing fails with the three closest titles. " +
			"Hevy has no server-side search, so the first title lookup downloads the whole template list once per provider run.",
		Attributes: attrs,
	}
}

func (*exerciseTemplateDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("title")),
	}
}

func (d *exerciseTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !d.requireClient(&resp.Diagnostics) {
		return
	}
	var cfg exerciseTemplateModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var found hevy.Template
	switch {
	case !cfg.ID.IsNull():
		t, err := d.client.GetExerciseTemplate(ctx, cfg.ID.ValueString())
		if errors.Is(err, hevy.ErrNotFound) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Exercise template not found",
				fmt.Sprintf("No exercise template with id %q exists on this Hevy account.", cfg.ID.ValueString()))
			return
		} else if err != nil {
			resp.Diagnostics.AddError("Unable to read exercise template", err.Error())
			return
		}
		found = *t
	default:
		title := cfg.Title.ValueString()
		cache, err := d.client.Templates(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Unable to list exercise templates", err.Error())
			return
		}
		matches := cache.ByTitle(title)
		switch len(matches) {
		case 0:
			titles := make([]string, 0, len(cache.All()))
			for _, t := range cache.All() {
				titles = append(titles, t.Title)
			}
			msg := fmt.Sprintf("No exercise template is titled %q (case-insensitive).", title)
			if near := closestTitles(title, titles, 3); len(near) > 0 {
				msg += " Closest titles: " + quoteJoin(near) + "."
			}
			resp.Diagnostics.AddAttributeError(path.Root("title"), "Exercise template not found", msg)
			return
		case 1:
			found = matches[0]
		default:
			var ids []string
			for _, m := range matches {
				kind := "built-in"
				if m.IsCustom {
					kind = "custom"
				}
				ids = append(ids, fmt.Sprintf("%s (%s)", m.ID, kind))
			}
			resp.Diagnostics.AddAttributeError(path.Root("title"), "Ambiguous exercise template title",
				fmt.Sprintf("%d exercise templates are titled %q: %s. Look the one you want up by id instead.",
					len(matches), title, strings.Join(ids, ", ")))
			return
		}
	}

	m, diags := templateModel(found)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func quoteJoin(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(q, ", ")
}
