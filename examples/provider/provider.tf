terraform {
  required_providers {
    nomploy = {
      source = "nomploy/nomploy"
    }
  }
}

# Both can also come from NOMPLOY_ENDPOINT / NOMPLOY_API_KEY.
provider "nomploy" {
  endpoint = "https://nomploy.example.com"
  api_key  = var.nomploy_api_key
}

variable "nomploy_api_key" {
  type      = string
  sensitive = true
}
