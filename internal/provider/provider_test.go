package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// These are acceptance tests in the Terraform sense (they drive the real
// `terraform` binary through plan/apply/import/destroy), but against the
// in-memory fakeAPI rather than a live panel. Run with TF_ACC=1.

var testFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"nomploy": providerserver.NewProtocol6WithError(New("test")()),
}

func setup(t *testing.T) *fakeAPI {
	api := newFakeAPI(t)
	t.Setenv("NOMPLOY_ENDPOINT", api.server.URL)
	t.Setenv("NOMPLOY_API_KEY", fakeAPIKey)
	return api
}

func expectCount(api *fakeAPI, call string, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := api.count(call); got != want {
			return fmt.Errorf("%s: got %d calls, want %d", call, got, want)
		}
		return nil
	}
}

func expectRow(api *fakeAPI, router, key string, want any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		row := api.row(router)
		if row == nil {
			return fmt.Errorf("no %s row", router)
		}
		if got := row[key]; fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("%s.%s: got %v, want %v", router, key, got, want)
		}
		return nil
	}
}

func TestAccProject(t *testing.T) {
	api := setup(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: `resource "nomploy_project" "p" {
  name        = "demo"
  description = "made by terraform"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("nomploy_project.p", "id", "project-1"),
					resource.TestCheckResourceAttr("nomploy_project.p", "environment_id", "env-1"),
					expectRow(api, "project", "description", "made by terraform"),
				),
			},
			{
				ResourceName:      "nomploy_project.p",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Rename, and drop the description → it must be cleared, not left behind.
				Config: `resource "nomploy_project" "p" {
  name = "demo-2"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("nomploy_project.p", "environment_id", "env-1"),
					resource.TestCheckNoResourceAttr("nomploy_project.p", "description"),
					expectRow(api, "project", "name", "demo-2"),
					expectRow(api, "project", "description", ""),
				),
			},
		},
	})
	if api.row("project") != nil {
		t.Fatal("project was not destroyed")
	}
}

const stackConfig = `
resource "nomploy_project" "p" {
  name = "stack"
}

resource "nomploy_application" "app" {
  name            = "api"
  environment_id  = nomploy_project.p.environment_id
  app_name_prefix = "api"
  docker_image    = %q
  deploy          = true
}

resource "nomploy_domain" "d" {
  host             = "app.example.com"
  application_id   = nomploy_application.app.id
  port             = 80
  https            = true
  certificate_type = "letsencrypt"
}

resource "nomploy_postgres" "db" {
  name              = "db"
  environment_id    = nomploy_project.p.environment_id
  database_name     = "app"
  database_user     = "app"
  database_password = "s3cret_pw"
  deploy            = true
}

resource "nomploy_redis" "cache" {
  name              = "cache"
  environment_id    = nomploy_project.p.environment_id
  database_password = "redis_pw"
}

resource "nomploy_mongo" "m" {
  name              = "m"
  environment_id    = nomploy_project.p.environment_id
  database_user     = "mongo"
  database_password = "mongo_pw"
  replica_sets      = true
}

resource "nomploy_compose" "c" {
  name           = "stack"
  environment_id = nomploy_project.p.environment_id
  compose_file   = "services:\n  web:\n    image: nginx\n"
  deploy         = true
}

resource "nomploy_domain" "cd" {
  host         = "stack.example.com"
  compose_id   = nomploy_compose.c.id
  service_name = "web"
}
`

func TestAccStack(t *testing.T) {
	api := setup(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(stackConfig, "nginx:1.27"),
				Check: resource.ComposeAggregateTestCheckFunc(
					// The panel appends a suffix to the requested app name.
					resource.TestCheckResourceAttr("nomploy_application.app", "app_name", "api-abc123"),
					resource.TestCheckResourceAttr("nomploy_postgres.db", "app_name", "postgres-abc123"),
					resource.TestCheckResourceAttr("nomploy_compose.c", "app_name", "compose-abc123"),
					// Unset optionals stay null even though the panel has defaults for them.
					resource.TestCheckNoResourceAttr("nomploy_postgres.db", "docker_image"),
					resource.TestCheckNoResourceAttr("nomploy_domain.cd", "port"),
					expectRow(api, "application", "sourceType", "docker"),
					expectRow(api, "application", "dockerImage", "nginx:1.27"),
					expectRow(api, "mongo", "replicaSets", true),
					expectRow(api, "compose", "composeType", "nomad"),
					expectCount(api, "application.deploy", 1),
					expectCount(api, "postgres.deploy", 1),
					expectCount(api, "compose.deploy", 1),
					expectCount(api, "redis.deploy", 0),
					// A compose domain defaults its domainType; an application one leaves it to the panel.
					func(*terraform.State) error {
						for _, body := range api.allBodies("domain.create") {
							_, forCompose := body["composeId"]
							got, set := body["domainType"]
							if forCompose && got != "compose" {
								return fmt.Errorf("compose domain created with domainType %v", got)
							}
							if !forCompose && set {
								return fmt.Errorf("application domain sent domainType %v", got)
							}
						}
						return nil
					},
				),
			},
			{
				ResourceName:            "nomploy_application.app",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"deploy", "app_name_prefix"},
			},
			{
				ResourceName:            "nomploy_postgres.db",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"deploy", "docker_image"},
			},
			{
				ResourceName:      "nomploy_domain.d",
				ImportState:       true,
				ImportStateVerify: true,
				// Import adopts the panel's defaults for attributes the config leaves unset.
				ImportStateVerifyIgnore: []string{"path", "domain_type"},
			},
			{
				// New image → source re-saved and the app (only) redeployed in place.
				Config: fmt.Sprintf(stackConfig, "nginx:1.28"),
				Check: resource.ComposeAggregateTestCheckFunc(
					expectRow(api, "application", "dockerImage", "nginx:1.28"),
					expectCount(api, "application.create", 1),
					expectCount(api, "application.deploy", 2),
					expectCount(api, "postgres.deploy", 1),
					expectCount(api, "compose.deploy", 1),
				),
			},
		},
	})
	for _, router := range []string{"project", "application", "domain", "postgres", "redis", "mongo", "compose"} {
		if api.row(router) != nil {
			t.Errorf("%s was not destroyed", router)
		}
	}
	if got := api.lastBody("compose.delete")["deleteVolumes"]; got != false {
		t.Errorf("compose.delete deleteVolumes = %v, want false", got)
	}
}

func TestAccGitApplication(t *testing.T) {
	api := setup(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "nomploy_project" "p" { name = "git" }
resource "nomploy_application" "web" {
  name           = "web"
  environment_id = nomploy_project.p.environment_id
  git_url        = "https://example.com/you/repo.git"
  build_type     = "dockerfile"
  dockerfile     = "Dockerfile"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					expectRow(api, "application", "sourceType", "git"),
					expectRow(api, "application", "customGitBranch", "main"),
					expectRow(api, "application", "buildType", "dockerfile"),
					resource.TestCheckNoResourceAttr("nomploy_application.web", "git_branch"),
					expectCount(api, "application.deploy", 0),
				),
			},
			{
				// Turning deploy on is enough to trigger one.
				Config: `
resource "nomploy_project" "p" { name = "git" }
resource "nomploy_application" "web" {
  name           = "web"
  environment_id = nomploy_project.p.environment_id
  git_url        = "https://example.com/you/repo.git"
  build_type     = "dockerfile"
  dockerfile     = "Dockerfile"
  deploy         = true
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					expectCount(api, "application.deploy", 1),
					expectCount(api, "application.saveGitProvider", 1),
				),
			},
		},
	})
}

// A resource deleted in the panel is dropped from state and planned for re-creation.
func TestAccDisappears(t *testing.T) {
	api := setup(t)
	config := `
resource "nomploy_project" "p" { name = "gone" }
resource "nomploy_redis" "r" {
  name              = "r"
  environment_id    = nomploy_project.p.environment_id
  database_password = "pw"
}`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:          func() { api.deleteAll("redis") },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccValidation(t *testing.T) {
	setup(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: `resource "nomploy_application" "a" {
  name           = "a"
  environment_id = "env"
  docker_image   = "nginx"
  git_url        = "https://example.com/r.git"
}`,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config: `resource "nomploy_domain" "d" {
  host = "x.example.com"
}`,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config: `resource "nomploy_postgres" "db" {
  name              = "db"
  environment_id    = "env"
  database_name     = "app"
  database_user     = "app"
  database_password = "has space"
}`,
				ExpectError: regexp.MustCompile(`(?s)must not contain`),
			},
		},
	})
}

func TestAccMissingCredentials(t *testing.T) {
	t.Setenv("NOMPLOY_ENDPOINT", "")
	t.Setenv("NOMPLOY_API_KEY", "")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{{
			Config:      `resource "nomploy_project" "p" { name = "x" }`,
			ExpectError: regexp.MustCompile(`Missing nomploy (endpoint|API key)`),
		}},
	})
}
