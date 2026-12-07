resource "nomploy_postgres" "db" {
  name              = "db"
  environment_id    = nomploy_project.web.environment_id
  database_name     = "app"
  database_user     = "app"
  database_password = var.db_password
  deploy            = true
}
