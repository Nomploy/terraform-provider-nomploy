resource "nomploy_redis" "cache" {
  name              = "cache"
  environment_id    = nomploy_project.web.environment_id
  database_password = var.redis_password
  deploy            = true
}
