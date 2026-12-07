package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Nomploy/terraform-provider-nomploy/internal/client"
)

var (
	_ resource.Resource                = (*domainResource)(nil)
	_ resource.ResourceWithConfigure   = (*domainResource)(nil)
	_ resource.ResourceWithImportState = (*domainResource)(nil)
)

type domainResource struct {
	client *client.Client
}

type domainModel struct {
	ID              types.String `tfsdk:"id"`
	Host            types.String `tfsdk:"host"`
	ApplicationID   types.String `tfsdk:"application_id"`
	ComposeID       types.String `tfsdk:"compose_id"`
	Port            types.Int64  `tfsdk:"port"`
	HTTPS           types.Bool   `tfsdk:"https"`
	Path            types.String `tfsdk:"path"`
	ServiceName     types.String `tfsdk:"service_name"`
	CertificateType types.String `tfsdk:"certificate_type"`
	DomainType      types.String `tfsdk:"domain_type"`
}

func NewDomainResource() resource.Resource { return &domainResource{} }

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A domain routed to an application or a compose service. A domain change " +
			"takes effect on the service's next deploy.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Domain id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"host": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Hostname, e.g. `app.example.com`.",
			},
			"application_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Application to route to. Exactly one of `application_id` / `compose_id`. Changing it replaces the domain.",
				PlanModifiers:       replace,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("application_id"), path.MatchRoot("compose_id")),
				},
			},
			"compose_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Compose stack to route to (set `service_name` too). Changing it replaces the domain.",
				PlanModifiers:       replace,
			},
			"port": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Container port to route to. Panel default `3000`.",
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
			},
			"https": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Serve over HTTPS (requires `certificate_type`).",
			},
			"path": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Path prefix. Panel default `/`.",
			},
			"service_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Service inside the compose stack to route to.",
			},
			"certificate_type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "`letsencrypt`, `none` or `custom`.",
				Validators: []validator.String{
					stringvalidator.OneOf("letsencrypt", "none", "custom"),
				},
			},
			"domain_type": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "`application` or `compose`. When unset it follows which of " +
					"`application_id` / `compose_id` is set.",
				Validators: []validator.String{
					stringvalidator.OneOf("application", "compose", "preview"),
				},
			},
		},
	}
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req, resp)
}

// settings are the fields shared by domain.create and domain.update.
func (m *domainModel) settings() map[string]any {
	body := map[string]any{}
	putStr(body, "host", m.Host)
	putInt(body, "port", m.Port)
	putBool(body, "https", m.HTTPS)
	putStr(body, "path", m.Path)
	putStr(body, "serviceName", m.ServiceName)
	putStr(body, "certificateType", m.CertificateType)
	putStr(body, "domainType", m.DomainType)
	if m.DomainType.IsNull() && !m.ComposeID.IsNull() {
		body["domainType"] = "compose"
	}
	return body
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.settings()
	putStr(body, "applicationId", plan.ApplicationID)
	putStr(body, "composeId", plan.ComposeID)

	var out map[string]any
	if err := r.client.Post(ctx, "domain.create", body, &out); err != nil {
		resp.Diagnostics.AddError("Creating domain failed", err.Error())
		return
	}
	id := apiString(out, "domainId")
	if id == "" {
		resp.Diagnostics.AddError("Creating domain failed", "The API response did not include a domainId.")
		return
	}
	plan.ID = types.StringValue(id)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out map[string]any
	err := r.client.Get(ctx, "domain.one", map[string]string{"domainId": state.ID.ValueString()}, &out)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading domain failed", err.Error())
		return
	}

	importing := state.Host.IsNull()
	if v := apiString(out, "host"); v != "" {
		state.Host = types.StringValue(v)
	}
	state.ApplicationID = refreshStr(importing, state.ApplicationID, out, "applicationId")
	state.ComposeID = refreshStr(importing, state.ComposeID, out, "composeId")
	state.Port = refreshInt(importing, state.Port, out, "port")
	state.HTTPS = refreshBool(importing, state.HTTPS, out, "https")
	state.Path = refreshStr(importing, state.Path, out, "path")
	state.ServiceName = refreshStr(importing, state.ServiceName, out, "serviceName")
	state.CertificateType = refreshStr(importing, state.CertificateType, out, "certificateType")
	state.DomainType = refreshStr(importing, state.DomainType, out, "domainType")
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.settings()
	body["domainId"] = state.ID.ValueString()
	if err := r.client.Post(ctx, "domain.update", body, nil); err != nil {
		resp.Diagnostics.AddError("Updating domain failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Post(ctx, "domain.delete", map[string]any{"domainId": state.ID.ValueString()}, nil)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting domain failed", err.Error())
	}
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
