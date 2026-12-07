# terraform-provider-nomploy

Manage **[nomploy](https://nomploy.com)** services **as code** with Terraform /
OpenTofu. The provider drives the panel's existing REST API
(`<endpoint>/api/<router>.<procedure>`, `x-api-key` auth), so there is nothing
extra to install on the cluster.

It covers the same resources as the Pulumi provider
([Nomploy/pulumi-nomploy](https://github.com/Nomploy/pulumi-nomploy)).

> **Status:** new. The provider is exercised end to end by acceptance tests that
> drive the real `terraform` binary against an in-memory fake of the API. It has
> not been run against a live cluster yet.

## Resources

| Resource | Create | Read | Update | Delete |
|---|---|---|---|---|
| `nomploy_project` | `project.create` | `project.one` | `project.update` | `project.remove` |
| `nomploy_application` | `application.create` | `application.one` | `application.update` | `application.delete` |
| `nomploy_domain` | `domain.create` | `domain.one` | `domain.update` | `domain.delete` |
| `nomploy_postgres` / `_mysql` / `_mariadb` / `_mongo` / `_redis` | `<engine>.create` | `<engine>.one` | `<engine>.update` | `<engine>.remove` |
| `nomploy_compose` | `compose.create` | `compose.one` | `compose.update` | `compose.delete` |

- **`nomploy_project`** also creates the production environment; its
  `environment_id` feeds applications, databases and compose stacks.
- **`nomploy_application`** takes a **Docker image** (`docker_image` + optional
  registry credentials) **or** a **generic git repo** (`git_url` / `git_branch` /
  `build_type`).
- **`nomploy_compose`** takes a raw `compose_file` (translated to a Nomad job) or
  a `nomad_pack` + `nomad_pack_registry`.
- **`deploy = true`** on an application, database or compose stack deploys it on
  create and again whenever what it runs changes (image, source, compose file,
  database settings). Renaming or editing a description does not redeploy.

Every resource supports `terraform import <address> <id>`. Per-attribute reference:
[`docs/`](docs/).

## Usage

```hcl
terraform {
  required_providers {
    nomploy = {
      source = "nomploy/nomploy"
    }
  }
}

provider "nomploy" {
  endpoint = "https://nomploy.example.com" # or NOMPLOY_ENDPOINT
  api_key  = var.nomploy_api_key           # or NOMPLOY_API_KEY
}

resource "nomploy_project" "web" {
  name = "web"
}

resource "nomploy_postgres" "db" {
  name              = "db"
  environment_id    = nomploy_project.web.environment_id
  database_name     = "app"
  database_user     = "app"
  database_password = var.db_password
  deploy            = true
}

resource "nomploy_application" "api" {
  name           = "api"
  environment_id = nomploy_project.web.environment_id
  docker_image   = "ghcr.io/you/api:1.4.2"
  deploy         = true
}

resource "nomploy_domain" "api" {
  host             = "api.example.com"
  application_id   = nomploy_application.api.id
  port             = 8080
  https            = true
  certificate_type = "letsencrypt"
}
```

Create the **API key** in the panel under **Settings → API / Swagger**. The first
key has to come from the UI; after that the provider only needs the key.

A complete demo is in [`examples/stack`](examples/stack).

## Trying it before it is published

The provider is not on the Terraform Registry yet, so point Terraform at a local
build:

```bash
make build
```

```hcl
# ~/.terraformrc
provider_installation {
  dev_overrides {
    "nomploy/nomploy" = "/path/to/terraform-provider-nomploy"
  }
  direct {}
}
```

With a dev override, skip `terraform init` and run `terraform plan` / `apply`
directly.

## Notes

- **Unset optional attributes stay unset.** The panel fills in defaults (domain
  port `3000`, database image, git branch `main`, …). The provider leaves those
  out of state instead of reporting them as drift; attributes you do set are
  refreshed from the panel and drift on them is detected.
- **`app_name_prefix` vs `app_name`.** The panel appends a random suffix to the
  internal app name, so you set a prefix and read the generated `app_name`.
- **Database settings after the first deploy.** Changing `database_name`,
  `database_user` or a password updates the panel's record, not the already
  initialised database.
- **Database deploys are synchronous** (image pull, then job registration), so a
  cold pull can outlast the wait. The provider then warns that the deploy is
  still running instead of failing. Raise `deploy_wait_seconds` on the provider
  (default `120`) to wait longer.
- **Database placement.** Set `server_id` to pin a database to a node; when unset
  the panel places it.
- **`nomploy_compose` destroy keeps volumes** unless
  `delete_volumes_on_destroy = true`.
- **Domains take effect on the next deploy** of the service they point at.
- **Importing** adopts the panel's current values. `app_name_prefix` cannot be
  recovered on import — leave it out of the config for imported resources, or
  Terraform will plan a replacement.
- Secrets (`api_key`, passwords, `env`) are marked sensitive but, as with any
  Terraform provider, are stored in the state file. Protect your state.

## Development

```bash
make build   # go build
make test    # unit + acceptance tests against the fake API (needs terraform on PATH)
make docs    # regenerate docs/ from the schema and examples/
```

Releases are built by GoReleaser on a `v*` tag
([`.github/workflows/release.yml`](.github/workflows/release.yml)); publishing to
the Terraform Registry needs a GPG key (`GPG_PRIVATE_KEY`, `PASSPHRASE` secrets).

## License

Apache-2.0.
