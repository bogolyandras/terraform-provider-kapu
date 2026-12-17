resource "kapu_resource" "billing" {
  id       = "billing"
  audience = "https://billing.example.com"
  scopes   = ["billing:read", "billing:write"]

  roles = [
    { name = "viewer", scopes = ["billing:read"] },
    { name = "editor", scopes = ["billing:read", "billing:write"] },
  ]
}
