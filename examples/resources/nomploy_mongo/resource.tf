resource "nomploy_mongo" "db" {
  name              = "db"
  environment_id    = nomploy_project.web.environment_id
  database_user     = "app"
  database_password = var.db_password
  deploy            = true
}
