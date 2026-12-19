package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = (*userDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*userDataSource)(nil)
)

func NewUserDataSource() datasource.DataSource { return &userDataSource{} }

type userDataSource struct{ dataSourceBase }

type userModel struct {
	ID           types.String `tfsdk:"id"`
	Username     types.String `tfsdk:"username"`
	Name         types.String `tfsdk:"name"`
	URL          types.String `tfsdk:"url"`
	WeightUnit   types.String `tfsdk:"weight_unit"`
	DistanceUnit types.String `tfsdk:"distance_unit"`
	IsPro        types.Bool   `tfsdk:"is_pro"`
}

func (*userDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (*userDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The Hevy user the provider is authenticated as (`GET /v1/user/info`). " +
			"Handy as a check that credentials work.",
		Attributes: map[string]schema.Attribute{
			"id":            schema.StringAttribute{Computed: true, MarkdownDescription: "The user ID."},
			"username":      schema.StringAttribute{Computed: true, MarkdownDescription: "The user's username."},
			"name":          schema.StringAttribute{Computed: true, MarkdownDescription: "The user's display name."},
			"url":           schema.StringAttribute{Computed: true, MarkdownDescription: "The user's public profile URL."},
			"weight_unit":   schema.StringAttribute{Computed: true, MarkdownDescription: "Preferred weight unit: `kg` or `lbs`. The API itself always uses kg."},
			"distance_unit": schema.StringAttribute{Computed: true, MarkdownDescription: "Preferred distance unit: `kilometers` or `miles`."},
			"is_pro":        schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the user has an active Hevy Pro subscription."},
		},
	}
}

func (d *userDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !d.requireClient(&resp.Diagnostics) {
		return
	}
	u, err := d.client.UserInfo(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Hevy user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &userModel{
		ID:           types.StringValue(u.ID),
		Username:     types.StringValue(u.Username),
		Name:         types.StringValue(u.Name),
		URL:          types.StringValue(u.URL),
		WeightUnit:   types.StringValue(u.WeightUnit),
		DistanceUnit: types.StringValue(u.DistanceUnit),
		IsPro:        types.BoolValue(u.IsPro),
	})...)
}
