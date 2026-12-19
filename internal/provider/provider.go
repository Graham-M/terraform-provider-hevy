// Package provider implements the Terraform provider for Hevy.
package provider

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
	"github.com/Graham-M/terraform-provider-hevy/internal/hevy/api"
)

// Destroy modes (spec section 6).
const (
	DestroyModeRename  = "rename"
	DestroyModeAbandon = "abandon"
)

// Environment variables.
const (
	EnvAPIKey    = "HEVY_API_KEY"
	EnvTokenFile = "HEVY_TOKEN_FILE"
	EnvAuthURL   = "HEVY_AUTH_URL"
	EnvBaseURL   = "HEVY_BASE_URL"
)

var (
	_ provider.Provider              = (*hevyProvider)(nil)
	_ provider.ProviderWithFunctions = (*hevyProvider)(nil)
)

type hevyProvider struct {
	version string
	// httpClient, when set, is used for every API call. Tests use it to
	// guarantee the real API is unreachable.
	httpClient api.HttpRequestDoer
	// retry overrides the client's retry policy (tests make it instant).
	retry hevy.RetryPolicy
}

// New returns the provider factory used by main.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &hevyProvider{version: version} }
}

type providerModel struct {
	APIKey      types.String `tfsdk:"api_key"`
	TokenFile   types.String `tfsdk:"token_file"`
	AuthURL     types.String `tfsdk:"auth_url"`
	BaseURL     types.String `tfsdk:"base_url"`
	DestroyMode types.String `tfsdk:"destroy_mode"`
}

// configuredProvider is what resources and data sources receive from Configure.
type configuredProvider struct {
	Client      *hevy.Client
	DestroyMode string
}

func (p *hevyProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "hevy"
	resp.Version = p.version
}

func (p *hevyProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage [Hevy](https://www.hevyapp.com) workout routines as code.\n\n" +
			"Authenticate with a personal API key (`api_key`, needs Hevy Pro) or with an OAuth token cache " +
			"(`token_file`, written by `hevy-login`). Exactly one of the two must be given.\n\n" +
			"~> **The Hevy API has no DELETE** for routines, routine folders, custom exercise templates or " +
			"body measurements. See `destroy_mode`.",
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Personal Hevy API key, sent as the `api-key` header. " +
					"May also be set with the `" + EnvAPIKey + "` environment variable. " +
					"Mutually exclusive with `token_file`.",
			},
			"token_file": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Path to the OAuth token cache written by `hevy-login` " +
					"(default `~/.config/hevy/token.json`, used when no `api_key` is set). May also be set with `" + EnvTokenFile + "`. " +
					"The provider refreshes the access token in this file under a file lock, so many provider processes can share it. " +
					"Mutually exclusive with `api_key`.",
			},
			"auth_url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Base URL of the auth worker (see `auth-worker/`) that refreshes OAuth tokens; " +
					"the provider POSTs to `<auth_url>/refresh`. Must be https. May also be set with `" + EnvAuthURL + "`. " +
					"Only used together with `token_file`.",
			},
			"base_url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Base URL of the Hevy API. Defaults to `" + hevy.DefaultBaseURL + "`. " +
					"May also be set with `" + EnvBaseURL + "`. Mostly useful for tests.",
				Validators: []validator.String{httpURLValidator{}},
			},
			"destroy_mode": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "What `terraform destroy` does to objects Hevy cannot delete. One of `" + DestroyModeRename + "` (default) or `" + DestroyModeAbandon + "`. " +
					"With `" + DestroyModeRename + "`, routines are renamed with a `[destroyed] ` prefix and other undeletable objects are only removed from state. " +
					"With `" + DestroyModeAbandon + "`, objects are only removed from state. " +
					"Either way a warning is shown; nothing is silently left behind.",
				Validators: []validator.String{stringvalidator.OneOf(DestroyModeRename, DestroyModeAbandon)},
			},
		},
	}
}

func (p *hevyProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Values that are not known yet (e.g. computed from another resource)
	// cannot be used; Terraform calls Configure again at apply time.
	for name, v := range map[string]types.String{
		"api_key": cfg.APIKey, "token_file": cfg.TokenFile, "auth_url": cfg.AuthURL,
		"base_url": cfg.BaseURL, "destroy_mode": cfg.DestroyMode,
	} {
		if v.IsUnknown() {
			resp.Diagnostics.AddAttributeWarning(path.Root(name), "Unknown provider configuration",
				"The value is not known until apply, so the Hevy client is not configured yet.")
			return
		}
	}

	apiKey := valueOrEnv(cfg.APIKey, EnvAPIKey)
	tokenFile := valueOrEnv(cfg.TokenFile, EnvTokenFile)
	baseURL := valueOrEnv(cfg.BaseURL, EnvBaseURL)
	destroyMode := cfg.DestroyMode.ValueString()
	if cfg.DestroyMode.IsNull() || destroyMode == "" {
		destroyMode = DestroyModeRename
	}

	// A token_file counts as "set" only when given explicitly; the default
	// path (~/.config/hevy/token.json) is used only when no api_key is set.
	if apiKey == "" && tokenFile == "" {
		if def, err := hevy.DefaultTokenPath(); err == nil {
			if _, err := os.Stat(def); err == nil {
				tokenFile = def
			}
		}
	}
	switch {
	case apiKey != "" && tokenFile != "":
		resp.Diagnostics.AddError("Conflicting Hevy credentials",
			"Both an API key (api_key / "+EnvAPIKey+") and a token file (token_file / "+EnvTokenFile+") are set. "+
				"Exactly one is allowed: remove one of them.")
	case apiKey == "" && tokenFile == "":
		resp.Diagnostics.AddError("Missing Hevy credentials",
			"Set exactly one of api_key (or the "+EnvAPIKey+" environment variable) or token_file (or "+EnvTokenFile+"; "+
				"default ~/.config/hevy/token.json, written by hevy-login). "+
				"Personal API keys are on https://developers.hevy.com/api-key (Hevy Pro).")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	opts := hevy.Options{
		BaseURL:    baseURL,
		APIKey:     apiKey,
		UserAgent:  hevy.UserAgent(p.version),
		HTTPClient: p.httpClient,
		Retry:      p.retry,
	}
	if apiKey == "" {
		tokenFile, err := expandHome(tokenFile)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("token_file"), "Invalid token_file", err.Error())
			return
		}
		if _, err := os.Stat(tokenFile); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("token_file"), "Cannot read the OAuth token file",
				"Run hevy-login to create "+tokenFile+" ("+err.Error()+").")
			return
		}
		opts.TokenSource = hevy.NewTokenSource(tokenFile, valueOrEnv(cfg.AuthURL, EnvAuthURL), p.httpClient)
	}
	client, err := hevy.New(opts)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create the Hevy client", err.Error())
		return
	}

	data := &configuredProvider{Client: client, DestroyMode: destroyMode}
	resp.DataSourceData = data
	resp.ResourceData = data
}

func (p *hevyProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewUserDataSource,
		NewExerciseTemplateDataSource,
		NewExerciseTemplatesDataSource,
		NewRoutineFolderDataSource,
		NewExerciseHistoryDataSource,
	}
}

func (p *hevyProvider) Functions(context.Context) []func() function.Function {
	return []func() function.Function{
		NewLbToKgFunction,
		NewRoundToFunction,
		NewE1rmFunction,
		NewProgressFunction,
	}
}

func (p *hevyProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewBodyMeasurementResource,
		NewExerciseTemplateResource,
		NewPinnedNoteResource,
		NewRoutineFolderResource,
		NewRoutineResource,
	}
}

// expandHome expands a leading ~/ in a path.
func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(p, "~")), nil
	}
	return p, nil
}

func valueOrEnv(v types.String, env string) string {
	if !v.IsNull() && v.ValueString() != "" {
		return v.ValueString()
	}
	return os.Getenv(env)
}

type httpURLValidator struct{}

func (httpURLValidator) Description(context.Context) string { return "must be an http or https URL" }
func (v httpURLValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (httpURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.ValueString() == "" {
		return
	}
	u, err := url.Parse(req.ConfigValue.ValueString())
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid base_url", "base_url must be an http:// or https:// URL, got "+req.ConfigValue.String())
	}
}
