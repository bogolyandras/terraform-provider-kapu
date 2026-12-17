# AGENTS.md

Terraform provider for [kapu-idp-go](https://github.com/bogolyandras/kapu-idp-go) (a minimal OIDC identity provider). It wraps the IdP's admin API, documented in that repo at `docs/admin-api.md`. Registry address: `registry.terraform.io/bogolyandras/kapu`.

## Commands

```sh
go build ./...
go vet ./...
go test ./...      # unit tests only; no Terraform binary or running IdP needed
gofmt -l .         # must print nothing
```

## Layout

- `main.go`: serves the provider (`providerserver.Serve`); `version` is set by GoReleaser via ldflags.
- `internal/kapu/client.go`: HTTP client for `/admin/api/v1`. Fetches and caches a `client_credentials` token (scope `admin:config`), retries once on `401`, and returns `*APIError` (use `IsNotFound`).
- `internal/provider/provider.go`: provider schema (`issuer`, `admin_url`, `client_id`, `client_secret`, each with a `KAPU_*` env fallback) and resource registration.
- `internal/provider/client_resource.go`: `kapu_client`.
- `internal/provider/resource_resource.go`: `kapu_resource`.
- `internal/provider/helpers.go`: set/slice conversion helpers shared by the resources.
- `examples/`: sample `.tf` files, referenced from the README.
- `.goreleaser.yml`, `terraform-registry-manifest.json`, `.github/workflows/`: CI and tag-triggered release (needs `GPG_PRIVATE_KEY` and `GPG_PASSPHRASE` secrets).

## Design decisions and API quirks

- Built on terraform-plugin-framework (protocol 6). Resources are only `kapu_client` and `kapu_resource`. Users and role assignments need the `admin:users` scope, which is for the IdP's admin web app, so they are deliberately out of scope.
- The API is `PUT /{kind}/{id}`: the caller chooses the ID, `PUT` creates (201) or replaces (200). It would silently overwrite, so `Create` does a `GET` first and fails if the ID exists (the user must `terraform import`).
- Request bodies reject unknown fields and `null` lists. Never send `id`, `created_at`, `builtin` or `client_secret`; always send `[]` instead of nil for list fields (`setToSlice` guarantees this).
- `client_secret` is returned once, in the creation response. It is kept in state with `UseStateForUnknown` and is empty after an import. Secret rotation (`POST /clients/{id}/secret`) is not implemented.
- `confidential` cannot change on the server, so it has `RequiresReplace`. The `admin:config` scope cannot be granted through the API, so the provider's own client is created with the IdP's CLI and is not managed here.
- `name` and `grant_types` are optional and computed: the server defaults them (name to the ID, grants derived from scopes). They are intentionally not given `UseStateForUnknown`, because changing scopes can change the derived grants.
- Scopes, grant types, URIs and roles are sets, so server ordering never causes drift.
- Server-side constraints that surface as API errors: scope names and audiences are unique across resources (409); a scope a client still lists cannot be removed from a resource; a resource cannot be deleted while a client lists its scopes; the built-in `admin` resource is read-only.

## Testing status

Unit tests cover the API client (against `httptest`) and schema validity. There are no acceptance tests yet (they would need a Terraform binary and a running kapu-idp-go). Plan/apply/import behaviour has not been verified end to end.

## Conventions

- Keep the provider small: one file per resource, API calls only through `internal/kapu`.
- When the upstream admin API changes, update `internal/kapu`, the resource schemas, the README and this file together.
- Do not put credentials in examples or tests; use variables and env vars.
