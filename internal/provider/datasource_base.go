package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// dataSourceBase holds the configured client for a data source.
type dataSourceBase struct {
	client *hevy.Client
}

func (b *dataSourceBase) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	// ProviderData is nil while Terraform validates configuration, before
	// the provider is configured.
	if req.ProviderData == nil {
		return
	}
	d, ok := req.ProviderData.(*configuredProvider)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("expected *configuredProvider, got %T", req.ProviderData))
		return
	}
	b.client = d.Client
}

// requireClient adds an error and returns false if the provider is not configured.
func (b *dataSourceBase) requireClient(diags *diag.Diagnostics) bool {
	if b.client == nil {
		diags.AddError("Hevy provider is not configured",
			"The data source was read before the provider was configured. This usually means the provider configuration contains values that are not known yet.")
		return false
	}
	return true
}
