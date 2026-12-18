resource "kapu_resource" "billing" {
  id       = "billing"
  audience = "https://billing.example.com"
  scopes   = ["billing:read", "billing:write"]

  roles = [
    { name = "viewer", scopes = ["billing:read"] },
    { name = "editor", scopes = ["billing:read", "billing:write"] },
  ]
}

# A resource with groups, e.g. for a Forgejo instance. Groups appear in the `groups` claim of
# clients that request the `groups` scope plus a scope of this resource. Every group a role grants
# must be listed in `groups`.
resource "kapu_resource" "forgejo_a" {
  id       = "forgejo-a"
  name     = "Forgejo A"
  audience = "https://git-a.example.com"
  scopes   = ["forgejo-a:login"]
  groups   = ["admin", "user"]

  roles = [
    { name = "admin", scopes = ["forgejo-a:login"], groups = ["admin", "user"] },
    { name = "member", scopes = ["forgejo-a:login"], groups = ["user"] },
  ]
}

resource "kapu_client" "forgejo_a" {
  id            = "forgejo-a"
  name          = "Forgejo A"
  confidential  = true
  scopes        = setunion(["openid", "profile", "email", "groups"], kapu_resource.forgejo_a.scopes)
  redirect_uris = ["https://git-a.example.com/user/oauth2/kapu/callback"]
}
