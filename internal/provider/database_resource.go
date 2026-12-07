package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Nomploy/terraform-provider-nomploy/internal/client"
)

// All five engines share the same router verbs (create/one/update/remove/deploy)
// and a `<engine>Id` key, so one implementation serves nomploy_postgres,
// nomploy_mysql, nomploy_mariadb, nomploy_mongo and nomploy_redis. Only the
// engine-specific attributes differ.

var (
	_ resource.Resource                = (*databaseResource)(nil)
	_ resource.ResourceWithConfigure   = (*databaseResource)(nil)
	_ resource.ResourceWithImportState = (*databaseResource)(nil)
)

// Mirrors the panel's DATABASE_PASSWORD_REGEX: no shell-dangerous characters.
var databasePasswordRegex = regexp.MustCompile("^[a-zA-Z0-9@#%^&*()_+\\-=\\[\\]{}|;:,.<>?~`]*$")

const databasePasswordMessage = "must not contain $ ! ' \" \\ / or spaces"

// engineAttr maps an engine-specific Terraform attribute to its API field.
type engineAttr struct {
	tf, api   string
	required  bool
	sensitive bool
	password  bool
	isBool    bool
	desc      string
}

var engineAttrs = map[string][]engineAttr{
	"postgres": {
		{tf: "database_name", api: "databaseName", required: true, desc: "Database to create. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_user", api: "databaseUser", required: true, desc: "Database user. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_password", api: "databasePassword", required: true, sensitive: true, password: true, desc: "Database password. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
	},
	"mysql": {
		{tf: "database_name", api: "databaseName", required: true, desc: "Database to create. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_user", api: "databaseUser", required: true, desc: "Database user. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_password", api: "databasePassword", required: true, sensitive: true, password: true, desc: "Database password. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_root_password", api: "databaseRootPassword", sensitive: true, password: true, desc: "Root password. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
	},
	"mariadb": {
		{tf: "database_name", api: "databaseName", required: true, desc: "Database to create. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_user", api: "databaseUser", required: true, desc: "Database user. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_password", api: "databasePassword", required: true, sensitive: true, password: true, desc: "Database password. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_root_password", api: "databaseRootPassword", sensitive: true, password: true, desc: "Root password. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
	},
	"mongo": {
		{tf: "database_user", api: "databaseUser", required: true, desc: "Database user. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "database_password", api: "databasePassword", required: true, sensitive: true, password: true, desc: "Database password. Changing it after the first deploy updates the panel's record only, not the already-initialised database."},
		{tf: "replica_sets", api: "replicaSets", isBool: true, desc: "Run as a replica set."},
	},
	"redis": {
		{tf: "database_password", api: "databasePassword", required: true, sensitive: true, desc: "Redis password."},
	},
}

type databaseResource struct {
	engine string
	client *client.Client
}

func newDatabaseResource(engine string) func() resource.Resource {
	return func() resource.Resource { return &databaseResource{engine: engine} }
}

func (r *databaseResource) idKey() string { return r.engine + "Id" }

func (r *databaseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.engine
}

func (r *databaseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Database id.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Display name.",
		},
		"environment_id": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Environment to create the database in. Changing it replaces the database.",
			PlanModifiers:       replace,
		},
		"app_name_prefix": schema.StringAttribute{
			Optional: true,
			MarkdownDescription: "Prefix for the generated internal app name; the panel appends a random " +
				"suffix. Changing it replaces the database.",
			PlanModifiers: replace,
		},
		"app_name": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Internal app name generated by the panel.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"description": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Description.",
		},
		"server_id": schema.StringAttribute{
			Optional: true,
			MarkdownDescription: "Server (node) to run on. When unset the panel places the database " +
				"itself. Changing it replaces the database.",
			PlanModifiers: replace,
		},
		"docker_image": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Image to run. When unset the panel uses its default for the engine.",
		},
		"deploy": schema.BoolAttribute{
			Optional:            true,
			MarkdownDescription: "Deploy on create, and redeploy when the configuration changes.",
		},
	}
	for _, a := range engineAttrs[r.engine] {
		if a.isBool {
			attrs[a.tf] = schema.BoolAttribute{Optional: true, MarkdownDescription: a.desc}
			continue
		}
		s := schema.StringAttribute{
			Required:            a.required,
			Optional:            !a.required,
			Sensitive:           a.sensitive,
			MarkdownDescription: a.desc,
		}
		if a.password {
			s.Validators = []validator.String{
				stringvalidator.RegexMatches(databasePasswordRegex, databasePasswordMessage),
			}
		}
		attrs[a.tf] = s
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "A managed " + r.engine + " database. With `deploy = true` it is deployed " +
			"on create and redeployed when its configuration changes.",
		Attributes: attrs,
	}
}

func (r *databaseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req, resp)
}

// The schema is engine-dependent, so values are read/written per attribute
// instead of through one struct model.

// attrGetter is satisfied by tfsdk.Plan and tfsdk.State.
type attrGetter interface {
	GetAttribute(context.Context, path.Path, interface{}) diag.Diagnostics
}

func getStr(ctx context.Context, src attrGetter, diags *diag.Diagnostics, name string) types.String {
	var v types.String
	diags.Append(src.GetAttribute(ctx, path.Root(name), &v)...)
	return v
}

func getBool(ctx context.Context, src attrGetter, diags *diag.Diagnostics, name string) types.Bool {
	var v types.Bool
	diags.Append(src.GetAttribute(ctx, path.Root(name), &v)...)
	return v
}

func setAttr(ctx context.Context, state *tfsdk.State, diags *diag.Diagnostics, name string, v attr.Value) {
	diags.Append(state.SetAttribute(ctx, path.Root(name), v)...)
}

// configBody collects the settings sent to both <engine>.create and .update.
// Unset attributes are omitted (the panel applies its defaults).
func (r *databaseResource) configBody(ctx context.Context, plan tfsdk.Plan, diags *diag.Diagnostics) map[string]any {
	body := map[string]any{}
	putStr(body, "name", getStr(ctx, plan, diags, "name"))
	putStr(body, "dockerImage", getStr(ctx, plan, diags, "docker_image"))
	for _, a := range engineAttrs[r.engine] {
		if a.isBool {
			putBool(body, a.api, getBool(ctx, plan, diags, a.tf))
		} else {
			putStr(body, a.api, getStr(ctx, plan, diags, a.tf))
		}
	}
	return body
}

func (r *databaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	diags := &resp.Diagnostics
	body := r.configBody(ctx, req.Plan, diags)
	putStr(body, "appName", getStr(ctx, req.Plan, diags, "app_name_prefix"))
	putStr(body, "description", getStr(ctx, req.Plan, diags, "description"))
	putStr(body, "environmentId", getStr(ctx, req.Plan, diags, "environment_id"))
	putStr(body, "serverId", getStr(ctx, req.Plan, diags, "server_id"))
	deploy := getBool(ctx, req.Plan, diags, "deploy")
	if diags.HasError() {
		return
	}

	var out map[string]any
	if err := r.client.Post(ctx, r.engine+".create", body, &out); err != nil {
		diags.AddError("Creating "+r.engine+" failed", err.Error())
		return
	}
	id := apiString(out, r.idKey())
	if id == "" {
		diags.AddError("Creating "+r.engine+" failed", "The API response did not include a "+r.idKey()+".")
		return
	}

	// Save now: the database exists even if the deploy below fails.
	resp.State.Raw = req.Plan.Raw
	setAttr(ctx, &resp.State, diags, "id", types.StringValue(id))
	setAttr(ctx, &resp.State, diags, "app_name", types.StringValue(apiString(out, "appName")))
	if diags.HasError() {
		return
	}

	if deploy.ValueBool() {
		triggerDeploy(ctx, r.client, diags, r.engine+".deploy", map[string]any{r.idKey(): id})
	}
}

func (r *databaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	diags := &resp.Diagnostics
	id := getStr(ctx, req.State, diags, "id")
	name := getStr(ctx, req.State, diags, "name")
	if diags.HasError() {
		return
	}

	var out map[string]any
	err := r.client.Get(ctx, r.engine+".one", map[string]string{r.idKey(): id.ValueString()}, &out)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		diags.AddError("Reading "+r.engine+" failed", err.Error())
		return
	}

	importing := name.IsNull()
	if v := apiString(out, "name"); v != "" {
		setAttr(ctx, &resp.State, diags, "name", types.StringValue(v))
	}
	if v := apiString(out, "appName"); v != "" {
		setAttr(ctx, &resp.State, diags, "app_name", types.StringValue(v))
	}
	if v := apiString(out, "environmentId"); v != "" {
		setAttr(ctx, &resp.State, diags, "environment_id", types.StringValue(v))
	}
	for tf, api := range map[string]string{
		"description":  "description",
		"server_id":    "serverId",
		"docker_image": "dockerImage",
	} {
		setAttr(ctx, &resp.State, diags, tf, refreshStr(importing, getStr(ctx, req.State, diags, tf), out, api))
	}
	for _, a := range engineAttrs[r.engine] {
		if a.isBool {
			setAttr(ctx, &resp.State, diags, a.tf, refreshBool(importing, getBool(ctx, req.State, diags, a.tf), out, a.api))
		} else {
			setAttr(ctx, &resp.State, diags, a.tf, refreshStr(importing, getStr(ctx, req.State, diags, a.tf), out, a.api))
		}
	}
}

func (r *databaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	diags := &resp.Diagnostics
	id := getStr(ctx, req.State, diags, "id").ValueString()

	body := r.configBody(ctx, req.Plan, diags)
	body[r.idKey()] = id
	putStrClearing(body, "description",
		getStr(ctx, req.State, diags, "description"), getStr(ctx, req.Plan, diags, "description"))

	// Redeploy only when something that affects the running database changed.
	configChanged := !getStr(ctx, req.State, diags, "docker_image").Equal(getStr(ctx, req.Plan, diags, "docker_image"))
	for _, a := range engineAttrs[r.engine] {
		if a.isBool {
			configChanged = configChanged || !getBool(ctx, req.State, diags, a.tf).Equal(getBool(ctx, req.Plan, diags, a.tf))
		} else {
			configChanged = configChanged || !getStr(ctx, req.State, diags, a.tf).Equal(getStr(ctx, req.Plan, diags, a.tf))
		}
	}
	priorDeploy := getBool(ctx, req.State, diags, "deploy")
	deploy := getBool(ctx, req.Plan, diags, "deploy")
	if diags.HasError() {
		return
	}

	if err := r.client.Post(ctx, r.engine+".update", body, nil); err != nil {
		diags.AddError("Updating "+r.engine+" failed", err.Error())
		return
	}
	resp.State.Raw = req.Plan.Raw

	if deploy.ValueBool() && (configChanged || deployTurnedOn(priorDeploy, deploy)) {
		triggerDeploy(ctx, r.client, diags, r.engine+".deploy", map[string]any{r.idKey(): id})
	}
}

func (r *databaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	id := getStr(ctx, req.State, &resp.Diagnostics, "id")
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Post(ctx, r.engine+".remove", map[string]any{r.idKey(): id.ValueString()}, nil)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting "+r.engine+" failed", err.Error())
	}
}

func (r *databaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
