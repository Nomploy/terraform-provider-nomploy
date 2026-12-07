package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Nomploy/terraform-provider-nomploy/internal/client"
)

var (
	_ resource.Resource                = (*projectResource)(nil)
	_ resource.ResourceWithConfigure   = (*projectResource)(nil)
	_ resource.ResourceWithImportState = (*projectResource)(nil)
)

type projectResource struct {
	client *client.Client
}

type projectModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Env           types.String `tfsdk:"env"`
	EnvironmentID types.String `tfsdk:"environment_id"`
}

func NewProjectResource() resource.Resource { return &projectResource{} }

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A nomploy project. Creating one also creates its default (production) " +
			"environment, exposed as `environment_id` for applications, databases and compose stacks.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Project id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Project name.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Project description.",
			},
			"env": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Project-level shared environment variables (`KEY=value` lines).",
			},
			"environment_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Id of the project's default environment.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *projectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req, resp)
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := map[string]any{}
	putStr(body, "name", plan.Name)
	putStr(body, "description", plan.Description)
	putStr(body, "env", plan.Env)

	var out struct {
		Project struct {
			ProjectID string `json:"projectId"`
		} `json:"project"`
		Environment struct {
			EnvironmentID string `json:"environmentId"`
		} `json:"environment"`
	}
	if err := r.client.Post(ctx, "project.create", body, &out); err != nil {
		resp.Diagnostics.AddError("Creating project failed", err.Error())
		return
	}
	if out.Project.ProjectID == "" {
		resp.Diagnostics.AddError("Creating project failed", "The API response did not include a projectId.")
		return
	}

	plan.ID = types.StringValue(out.Project.ProjectID)
	if out.Environment.EnvironmentID != "" {
		plan.EnvironmentID = types.StringValue(out.Environment.EnvironmentID)
	} else {
		plan.EnvironmentID = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out map[string]any
	err := r.client.Get(ctx, "project.one", map[string]string{"projectId": state.ID.ValueString()}, &out)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading project failed", err.Error())
		return
	}

	importing := state.Name.IsNull()
	if name := apiString(out, "name"); name != "" {
		state.Name = types.StringValue(name)
	}
	state.Description = refreshStr(importing, state.Description, out, "description")
	state.Env = refreshStr(importing, state.Env, out, "env")
	if state.EnvironmentID.IsNull() || state.EnvironmentID.ValueString() == "" {
		state.EnvironmentID = defaultEnvironmentID(out)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// defaultEnvironmentID picks the project's default environment out of a
// project.one response (used when importing).
func defaultEnvironmentID(project map[string]any) types.String {
	envs, _ := project["environments"].([]any)
	first := ""
	for _, e := range envs {
		env, ok := e.(map[string]any)
		if !ok {
			continue
		}
		id := apiString(env, "environmentId")
		if id == "" {
			continue
		}
		if isDefault, _ := env["isDefault"].(bool); isDefault {
			return types.StringValue(id)
		}
		if first == "" {
			first = id
		}
	}
	if first == "" {
		return types.StringNull()
	}
	return types.StringValue(first)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := map[string]any{
		"projectId": plan.ID.ValueString(),
		"name":      plan.Name.ValueString(),
	}
	putStrClearing(body, "description", state.Description, plan.Description)
	putStrClearing(body, "env", state.Env, plan.Env)
	if err := r.client.Post(ctx, "project.update", body, nil); err != nil {
		resp.Diagnostics.AddError("Updating project failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Post(ctx, "project.remove", map[string]any{"projectId": state.ID.ValueString()}, nil)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting project failed", err.Error())
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
