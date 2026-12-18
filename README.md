# terraform-provider-kapu

Terraform provider for [kapu-idp-go](https://github.com/bogolyandras/kapu-idp-go), a minimal OIDC identity provider. It wraps the IdP's [admin API](https://github.com/bogolyandras/kapu-idp-go/blob/main/docs/admin-api.md) (`/admin/api/v1`).

## Resources

| Resource | Manages |
|---|---|
| `kapu_client` | OAuth/OIDC clients: scopes, grants, redirect URIs. Confidential clients expose a generated `client_secret` (sensitive, returned by the server only once). |
| `kapu_resource` | Protected resources (APIs): audience, scopes, groups and roles. |

Users and role assignments need the `admin:users` scope, which belongs to the separate admin web app, so they are intentionally not part of this provider.

## Bootstrap

The provider logs in with the `client_credentials` grant. Create that client once on the IdP host:

```sh
kapu-idp-go client add --id terraform --scope admin:config
```

Then configure the provider (see [examples](examples)):

```hcl
provider "kapu" {
  issuer        = "https://id.example.com"
  client_id     = "terraform"
  client_secret = var.kapu_client_secret
}
```

Every setting can come from the environment instead: `KAPU_ISSUER`, `KAPU_CLIENT_ID`, `KAPU_CLIENT_SECRET`, and `KAPU_ADMIN_URL` (only if the admin API runs on its own listener).

## Notes

- `kapu_client` and `kapu_resource` refuse to adopt an existing ID on create, because the API's `PUT` would overwrite it. Use `terraform import kapu_client.x <id>` first. An imported client has an empty `client_secret`.
- The `admin:config` scope cannot be granted through the API, so the provider's own client is not managed by Terraform.
- A scope that a client still lists cannot be removed from a resource, and a resource cannot be deleted while a client lists its scopes; Terraform's dependency graph handles this when the client references the resource.

- `kapu_resource.groups` and `roles[].groups` need a server with groups support. The body of every `PUT` is the whole desired state and the provider always sends both fields (`[]` when empty), so **do not apply with an older provider once groups exist**: it would clear them. A new provider against an old server fails with `400` (unknown field `groups`). Rollout: upgrade the server, then the provider, then add groups.
- A role may only grant groups listed in the resource's `groups`; this is checked at plan time.

## Development

```sh
go build ./...
go test ./...
```

To try a local build, point a `dev_overrides` block in `~/.terraformrc` at the directory containing the built binary. Releases are made with GoReleaser when a `v*` tag is pushed (needs `GPG_PRIVATE_KEY` and `GPG_PASSPHRASE` repository secrets).

## License

[MIT](LICENSE)
