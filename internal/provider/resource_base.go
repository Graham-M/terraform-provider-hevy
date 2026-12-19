package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

// resourceBase holds the configured client for a resource.
type resourceBase struct {
	client *hevy.Client
	// destroyMode is the provider's destroy_mode (rename or abandon).
	destroyMode string
}

func (b *resourceBase) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	b.destroyMode = d.DestroyMode
}

// requireClient adds an error and returns false if the provider is not configured.
func (b *resourceBase) requireClient(diags *diag.Diagnostics) bool {
	if b.client == nil {
		diags.AddError("Hevy provider is not configured",
			"The resource was used before the provider was configured. This usually means the provider configuration contains values that are not known yet.")
		return false
	}
	return true
}
