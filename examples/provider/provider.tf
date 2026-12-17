terraform {
  required_providers {
    kapu = {
      source = "bogolyandras/kapu"
    }
  }
}

# Credentials can also come from KAPU_ISSUER, KAPU_CLIENT_ID and KAPU_CLIENT_SECRET.
provider "kapu" {
  issuer        = "https://id.example.com"
  client_id     = "terraform"
  client_secret = var.kapu_client_secret
}

variable "kapu_client_secret" {
  type      = string
  sensitive = true
}
