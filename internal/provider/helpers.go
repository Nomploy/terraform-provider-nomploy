package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Nomploy/terraform-provider-nomploy/internal/client"
)

// clientFrom extracts the configured API client in a resource's Configure.
func clientFrom(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *client.Client, got %T. This is a bug in the provider.", req.ProviderData))
		return nil
	}
	return c
}

// ─── request-body builders ───────────────────────────────────────────────────
// The API's zod schemas reject JSON null for most unset string fields, so
// create/update bodies simply omit attributes that are not set.

func putStr(body map[string]any, key string, v types.String) {
	if !v.IsNull() && !v.IsUnknown() {
		body[key] = v.ValueString()
	}
}

func putBool(body map[string]any, key string, v types.Bool) {
	if !v.IsNull() && !v.IsUnknown() {
		body[key] = v.ValueBool()
	}
}

func putInt(body map[string]any, key string, v types.Int64) {
	if !v.IsNull() && !v.IsUnknown() {
		body[key] = v.ValueInt64()
	}
}

// putStrClearing is putStr for updates: an attribute that was managed and has
// now been removed from config is sent as "" so the panel clears it. One that
// was never managed is left out, so values set in the panel UI are not wiped.
func putStrClearing(body map[string]any, key string, prior, planned types.String) {
	switch {
	case !planned.IsNull() && !planned.IsUnknown():
		body[key] = planned.ValueString()
	case !prior.IsNull():
		body[key] = ""
	}
}

// strOrNil is for the few `save*` endpoints whose fields are required-present
// but nullable: an unset attribute is sent as an explicit null.
func strOrNil(v types.String) any {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return v.ValueString()
}

func strOr(v types.String, fallback string) string {
	if v.IsNull() || v.IsUnknown() {
		return fallback
	}
	return v.ValueString()
}

// ─── response readers ────────────────────────────────────────────────────────

func apiString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// Optional attributes are only refreshed from the API when Terraform manages
// them (set in state) or the resource is being imported. An attribute the user
// left unset stays null even though the panel fills in a default — otherwise
// every server-side default would show up as a permanent diff.

func refreshStr(importing bool, prior types.String, m map[string]any, key string) types.String {
	if !importing && prior.IsNull() {
		return prior
	}
	s := apiString(m, key)
	if s == "" {
		if !prior.IsNull() && prior.ValueString() == "" {
			return prior
		}
		return types.StringNull()
	}
	return types.StringValue(s)
}

func refreshBool(importing bool, prior types.Bool, m map[string]any, key string) types.Bool {
	if !importing && prior.IsNull() {
		return prior
	}
	b, ok := m[key].(bool)
	if !ok {
		return types.BoolNull()
	}
	return types.BoolValue(b)
}

func refreshInt(importing bool, prior types.Int64, m map[string]any, key string) types.Int64 {
	if !importing && prior.IsNull() {
		return prior
	}
	f, ok := m[key].(float64)
	if !ok {
		return types.Int64Null()
	}
	return types.Int64Value(int64(f))
}

// ─── deploys ─────────────────────────────────────────────────────────────────

// triggerDeploy fires a deploy and turns a wait-timeout into a warning.
func triggerDeploy(ctx context.Context, c *client.Client, diags *diag.Diagnostics, procedure string, body map[string]any) {
	timedOut, err := c.Trigger(ctx, procedure, body)
	if err != nil {
		diags.AddError("Deploy failed", err.Error())
		return
	}
	if timedOut {
		diags.AddWarning("Deploy still running",
			fmt.Sprintf("%s did not return within %s. The deploy was accepted and is still running; "+
				"check the service in the panel. Raise the provider's deploy_wait_seconds to wait longer.",
				procedure, c.DeployWait))
	}
}

// deployTurnedOn reports a deploy flag going from off/unset to on.
func deployTurnedOn(prior, planned types.Bool) bool {
	return planned.ValueBool() && !prior.ValueBool()
}
