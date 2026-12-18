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
- Scopes, grant types, URIs, groups and roles are sets, so server ordering never causes drift.
- Groups (see the upstream `docs/CHANGE1-admin-api-terraform.md`): `kapu_resource.groups` (optional, defaults to an empty set) and `roles[].groups` (optional). Replace semantics: both are always sent, as `[]` when empty, because omitting them clears them on the server. `ValidateConfig` rejects a role group that is not in `groups`. Nested set attributes cannot have defaults, so an empty `roles[].groups` is read back as null unless the prior plan/state had an explicit empty set (`applyResource`). An absent field (older server) is treated as empty. Never apply with a provider that predates groups once groups exist.
- Server-side constraints that surface as API errors: scope names and audiences are unique across resources (409); a scope a client still lists cannot be removed from a resource; a resource cannot be deleted while a client lists its scopes; the built-in `admin` resource is read-only.

## Testing status

Unit tests cover the API client (against `httptest`) and schema validity. There are no acceptance tests yet (they would need a Terraform binary and a running kapu-idp-go). Plan/apply/import behaviour has not been verified end to end.

## Conventions

- Keep the provider small: one file per resource, API calls only through `internal/kapu`.
- When the upstream admin API changes, update `internal/kapu`, the resource schemas, the README and this file together.
- Do not put credentials in examples or tests; use variables and env vars.

## Planned end-to-end testing (not implemented yet)

Goal: verify real plan/apply/import/destroy behaviour against a live kapu-idp-go, which unit tests cannot cover.

**Setup (planned)**
- Use `terraform-plugin-testing` acceptance tests in `internal/provider`, gated by `TF_ACC=1`, so plain `go test ./...` stays hermetic. Needs a `terraform` binary on `PATH`.
- Start a throwaway kapu-idp-go (built from the upstream repo or its Dockerfile) with a temp SQLite file (`KAPU_DB_PATH`) and `KAPU_ISSUER=http://localhost:<port>`.
- Bootstrap exactly as production does: `kapu-idp-go client add --id terraform --scope admin:config`, capture the printed secret, and pass it to the provider through `KAPU_ISSUER`, `KAPU_CLIENT_ID` and `KAPU_CLIENT_SECRET`. Never hard-code a secret.
- CI: a separate workflow job (not the default `go test` job) that installs Terraform and runs `TF_ACC=1 go test ./internal/provider/...`.

**Scenarios to cover**
1. Provider auth: bad secret fails with a clear error; missing `issuer`, `client_id` or `client_secret` is a config error; env-var fallbacks work.
2. `kapu_resource` lifecycle: create, a second plan is empty (no drift from set ordering, defaulted `name`, `roles`, `groups`, and role `groups` left unset or set to `[]`), update scopes and roles, import by ID, destroy.
3. `kapu_client` lifecycle: confidential client gets a non-empty sensitive `client_secret` that survives later updates and refreshes; a public client (`confidential = false`) has an empty secret; the second plan is empty.
4. `kapu_client` import: state matches config except `client_secret`, which is empty (expect `ImportStateVerifyIgnore`).
5. Groups: add and drop a group (the roles lose it), a role group missing from `groups` fails at plan time, and a new provider against a server without groups fails with `400`.
6. Replace semantics: changing `id` or `confidential` forces replacement; changing `scopes` updates in place and may change the computed `grant_types`.
7. Create guard: creating a client or resource whose ID already exists fails with the "already exists" error instead of overwriting it.
8. Out-of-band changes: deleting the object with the API or CLI makes the next plan recreate it (Read removes it from state); changing it out of band shows drift.
9. Dependencies: a client that lists a resource's scopes (`scopes = kapu_resource.x.scopes`) applies in order and destroys in reverse order. Removing a scope a client still lists, or deleting a resource a client still uses, surfaces the server's error.
10. Conflicts: a duplicate audience or scope name across two resources gives a `409` error.
11. Protected cases: managing the built-in `admin` resource is refused (`403`); a client requesting `admin:config` through the API is rejected.
12. Token lifetime: access tokens last 10 minutes, so one long apply must keep working (the client renews tokens early and retries once on `401`). Test the retry with a revoked or expired token.

**Open questions**
- Whether to run the IdP as a Docker container (needs Docker in CI) or as a binary built from a pinned upstream commit. Prefer pinning the upstream version either way, since the admin API is still changing.
- Whether to add a small `kapu_client` secret-rotation resource or attribute first, since it changes scenario 3.
