# A machine client that calls the billing API.
resource "kapu_client" "orders" {
  id     = "orders-svc"
  name   = "Orders service"
  scopes = kapu_resource.billing.scopes
}

output "orders_secret" {
  value     = kapu_client.orders.client_secret
  sensitive = true
}

# A browser app using authorization code + PKCE.
resource "kapu_client" "web" {
  id            = "web-app"
  confidential  = false
  scopes        = ["openid", "profile", "email"]
  redirect_uris = ["https://app.example.com/callback"]
}
