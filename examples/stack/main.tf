# Demo: a project → Postgres + application → domain.
#
#   export NOMPLOY_ENDPOINT=https://your-nomploy-instance.com
#   export NOMPLOY_API_KEY=<your x-api-key>
#   terraform apply -var db_password=... [-var host=app.example.com]

terraform {
  required_providers {
    nomploy = {
      source = "nomploy/nomploy"
    }
  }
}

provider "nomploy" {}

variable "db_password" {
  type      = string
  sensitive = true
}

variable "host" {
  type        = string
  default     = null
  description = "Optional: route this hostname to the application."
}

# Creating a project also creates its production environment.
resource "nomploy_project" "demo" {
  name        = "iac-demo"
  description = "Provisioned by Terraform"
}

resource "nomploy_postgres" "db" {
  name              = "db"
  environment_id    = nomploy_project.demo.environment_id
  database_name     = "app"
  database_user     = "app"
  database_password = var.db_password
  deploy            = true
}

resource "nomploy_application" "api" {
  name           = "api"
  environment_id = nomploy_project.demo.environment_id
  docker_image   = "nginxdemos/hello:latest"
  deploy         = true
}

resource "nomploy_domain" "api" {
  count            = var.host == null ? 0 : 1
  host             = var.host
  application_id   = nomploy_application.api.id
  port             = 80
  https            = true
  certificate_type = "letsencrypt"
}

output "project_id" {
  value = nomploy_project.demo.id
}

output "application_id" {
  value = nomploy_application.api.id
}

output "database_app_name" {
  value = nomploy_postgres.db.app_name
}
