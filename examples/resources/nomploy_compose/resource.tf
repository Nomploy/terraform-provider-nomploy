# A raw compose file, translated to a Nomad job …
resource "nomploy_compose" "stack" {
  name           = "stack"
  environment_id = nomploy_project.web.environment_id
  compose_file   = file("${path.module}/compose.yml")
  deploy         = true
}

# … or a Nomad Pack from a registry.
resource "nomploy_compose" "registry" {
  name                = "registry"
  environment_id      = nomploy_project.web.environment_id
  nomad_pack          = "zot"
  nomad_pack_registry = "github.com/Nomploy/nomad-packs"
  deploy              = true
}
