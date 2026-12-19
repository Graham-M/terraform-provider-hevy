package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

var (
	_ datasource.DataSource                     = (*routineFolderDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*routineFolderDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*routineFolderDataSource)(nil)
)

func NewRoutineFolderDataSource() datasource.DataSource { return &routineFolderDataSource{} }

type routineFolderDataSource struct{ dataSourceBase }

func (*routineFolderDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_routine_folder"
}

func (*routineFolderDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up one routine folder by `id` or by exact `title`.\n\n" +
			"A title lookup lists all folders and fails if none, or more than one, has that title (titles are matched exactly, including case).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "The folder ID. Set exactly one of `id` or `title`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"title": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "The folder title, matched exactly. Set exactly one of `id` or `title`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"index": schema.Int64Attribute{Computed: true, MarkdownDescription: "The folder's position in the list (0 is first)."},
		},
	}
}

func (*routineFolderDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("title")),
	}
}

func (d *routineFolderDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !d.requireClient(&resp.Diagnostics) {
		return
	}
	var cfg routineFolderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var found *hevy.RoutineFolder
	if !cfg.ID.IsNull() {
		f, err := d.client.GetRoutineFolder(ctx, cfg.ID.ValueString())
		if errors.Is(err, hevy.ErrNotFound) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Routine folder not found",
				fmt.Sprintf("No routine folder with id %q exists on this Hevy account.", cfg.ID.ValueString()))
			return
		} else if err != nil {
			resp.Diagnostics.AddError("Unable to read routine folder", err.Error())
			return
		}
		found = f
	} else {
		title := cfg.Title.ValueString()
		all, err := d.client.ListRoutineFolders(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Unable to list routine folders", err.Error())
			return
		}
		var matches []hevy.RoutineFolder
		for _, f := range all {
			if f.Title == title {
				matches = append(matches, f)
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddAttributeError(path.Root("title"), "Routine folder not found",
				fmt.Sprintf("No routine folder is titled %q (matching is exact, including case).", title))
			return
		case 1:
			found = &matches[0]
		default:
			ids := make([]string, len(matches))
			for i, m := range matches {
				ids[i] = m.ID
			}
			resp.Diagnostics.AddAttributeError(path.Root("title"), "Ambiguous routine folder title",
				fmt.Sprintf("%d routine folders are titled %q (ids %s). Look the one you want up by id instead.",
					len(matches), title, strings.Join(ids, ", ")))
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, routineFolderState(found))...)
}
