resource "nomploy_domain" "api" {
  host             = "api.example.com"
  application_id   = nomploy_application.api.id
  port             = 8080
  https            = true
  certificate_type = "letsencrypt"
}

# For a compose stack, name the service to route to.
resource "nomploy_domain" "stack" {
  host         = "stack.example.com"
  compose_id   = nomploy_compose.stack.id
  service_name = "web"
  port         = 80
}
