# A prebuilt image …
resource "nomploy_application" "api" {
  name           = "api"
  environment_id = nomploy_project.web.environment_id
  docker_image   = "ghcr.io/you/api:1.4.2"
  deploy         = true
}

# … or built from a git repository.
resource "nomploy_application" "site" {
  name           = "site"
  environment_id = nomploy_project.web.environment_id
  git_url        = "https://github.com/you/site.git"
  git_branch     = "main"
  build_type     = "dockerfile"
  dockerfile     = "Dockerfile"
  deploy         = true
}
