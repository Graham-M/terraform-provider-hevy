package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

var (
	_ datasource.DataSource              = (*exerciseTemplatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*exerciseTemplatesDataSource)(nil)
)

func NewExerciseTemplatesDataSource() datasource.DataSource { return &exerciseTemplatesDataSource{} }

type exerciseTemplatesDataSource struct{ dataSourceBase }

type exerciseTemplatesModel struct {
	PrimaryMuscleGroup types.String `tfsdk:"primary_muscle_group"`
	Equipment          types.String `tfsdk:"equipment"`
	Type               types.String `tfsdk:"type"`
	IsCustom           types.Bool   `tfsdk:"is_custom"`
	TitleContains      types.String `tfsdk:"title_contains"`
	ExerciseTemplates  types.List   `tfsdk:"exercise_templates"`
}

func (*exerciseTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_exercise_templates"
}

func (*exerciseTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nested := computedTemplateAttributes()
	nested["id"] = schema.StringAttribute{Computed: true, MarkdownDescription: "The exercise template ID."}
	nested["title"] = schema.StringAttribute{Computed: true, MarkdownDescription: "The exercise title."}
	resp.Schema = schema.Schema{
		MarkdownDescription: "List exercise templates, optionally filtered. All filters are applied by the provider " +
			"(Hevy has no server-side search) and combine with AND. Results keep the order the API returns them in. " +
			"A filter that matches nothing yields an empty list, not an error.",
		Attributes: map[string]schema.Attribute{
			"primary_muscle_group": schema.StringAttribute{Optional: true, MarkdownDescription: "Only templates with this primary muscle group, e.g. `chest`. Exact match, ignoring case."},
			"equipment":            schema.StringAttribute{Optional: true, MarkdownDescription: "Only templates with this equipment category, e.g. `barbell`. Exact match, ignoring case."},
			"type":                 schema.StringAttribute{Optional: true, MarkdownDescription: "Only templates of this exercise type, e.g. `weight_reps`. Exact match, ignoring case."},
			"is_custom":            schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for only custom exercises, `false` for only built-in ones."},
			"title_contains":       schema.StringAttribute{Optional: true, MarkdownDescription: "Only templates whose title contains this text, ignoring case."},
			"exercise_templates": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The matching templates.",
				NestedObject:        schema.NestedAttributeObject{Attributes: nested},
			},
		},
	}
}

func (d *exerciseTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !d.requireClient(&resp.Diagnostics) {
		return
	}
	var cfg exerciseTemplatesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cache, err := d.client.Templates(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list exercise templates", err.Error())
		return
	}

	// Never nil: an empty result is an empty list, not null.
	elems := []exerciseTemplateModel{}
	for _, t := range cache.All() {
		if !matchesFilters(t, cfg) {
			continue
		}
		m, diags := templateModel(t)
		resp.Diagnostics.Append(diags...)
		elems = append(elems, m)
	}
	list, diags := types.ListValueFrom(ctx, templateObjectType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.ExerciseTemplates = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

func matchesFilters(t hevy.Template, f exerciseTemplatesModel) bool {
	eq := func(want types.String, got string) bool {
		return want.IsNull() || strings.EqualFold(want.ValueString(), got)
	}
	if !eq(f.PrimaryMuscleGroup, t.PrimaryMuscleGroup) || !eq(f.Equipment, t.Equipment) || !eq(f.Type, t.Type) {
		return false
	}
	if !f.IsCustom.IsNull() && f.IsCustom.ValueBool() != t.IsCustom {
		return false
	}
	if !f.TitleContains.IsNull() && !strings.Contains(strings.ToLower(t.Title), strings.ToLower(f.TitleContains.ValueString())) {
		return false
	}
	return true
}
