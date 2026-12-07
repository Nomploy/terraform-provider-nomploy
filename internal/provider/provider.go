// Package provider implements the nomploy Terraform provider on top of the
// panel's REST API.
package provider

import (
	"context"
	"os"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Nomploy/terraform-provider-nomploy/internal/client"
)

var _ provider.Provider = (*nomployProvider)(nil)

type nomployProvider struct {
	version string
}

type providerModel struct {
	Endpoint          types.String `tfsdk:"endpoint"`
	APIKey            types.String `tfsdk:"api_key"`
	DeployWaitSeconds types.Int64  `tfsdk:"deploy_wait_seconds"`
}

// New returns the provider factory.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &nomployProvider{version: version}
	}
}

func (p *nomployProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "nomploy"
	resp.Version = p.version
}

func (p *nomployProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage [nomploy](https://nomploy.com) projects, applications, databases, " +
			"domains and compose stacks over the panel's REST API.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Base URL of the panel, e.g. `https://nomploy.example.com` " +
					"(no trailing `/api`). Falls back to the `NOMPLOY_ENDPOINT` environment variable.",
			},
			"api_key": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Panel API key (sent as `x-api-key`). Create one in the panel under " +
					"Settings → API. Falls back to the `NOMPLOY_API_KEY` environment variable.",
			},
			"deploy_wait_seconds": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "How long to wait for a deploy request to return before treating it as " +
					"accepted and still running. Database deploys are synchronous, so a cold image pull " +
					"can take a while. Default `120`.",
			},
		},
	}
}

func (p *nomployProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Unknown nomploy endpoint",
			"The endpoint depends on a value that is not known until apply. Set it statically or via NOMPLOY_ENDPOINT.")
	}
	if cfg.APIKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Unknown nomploy API key",
			"The API key depends on a value that is not known until apply. Set it statically or via NOMPLOY_API_KEY.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := os.Getenv("NOMPLOY_ENDPOINT")
	if !cfg.Endpoint.IsNull() {
		endpoint = cfg.Endpoint.ValueString()
	}
	apiKey := os.Getenv("NOMPLOY_API_KEY")
	if !cfg.APIKey.IsNull() {
		apiKey = cfg.APIKey.ValueString()
	}

	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing nomploy endpoint",
			"Set the provider's endpoint attribute or the NOMPLOY_ENDPOINT environment variable.")
	}
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Missing nomploy API key",
			"Set the provider's api_key attribute or the NOMPLOY_API_KEY environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	c := client.New(endpoint, apiKey, p.version)
	if !cfg.DeployWaitSeconds.IsNull() {
		if s := cfg.DeployWaitSeconds.ValueInt64(); s > 0 {
			c.DeployWait = time.Duration(s) * time.Second
		}
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *nomployProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewProjectResource,
		NewApplicationResource,
		NewDomainResource,
		NewComposeResource,
		newDatabaseResource("postgres"),
		newDatabaseResource("mysql"),
		newDatabaseResource("mariadb"),
		newDatabaseResource("mongo"),
		newDatabaseResource("redis"),
	}
}

func (p *nomployProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}
