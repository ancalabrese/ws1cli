# ws1cli

A command-line interface for [Workspace ONE UEM](https://www.omnissa.com/workspace-one/) (Omnissa).

Commands are generated directly from the official Omnissa Workspace ONE UEM Swagger/OpenAPI specifications (`euc-dev/ws1-uem-apis`), covering 1,026 operations across MAM, MCM, MDM, MEM, and System APIs (V1–V4) with automatic `Accept: application/json;version=N` header negotiation.

## Installation

```bash
go install github.com/ancalabrese/ws1cli/cmd/ws1@latest
```

Or build from source:

```bash
make build        # outputs bin/ws1
make install      # installs to $GOPATH/bin
```

## Setup

**1. Set your server:**

```bash
ws1 config --server as1831.awmdm.com --version 2607
```

**2. Authenticate with OAuth2 client credentials:**

```bash
ws1 login --client-id <client-id> --secret <client-secret>
```

By default the auth region is `na`. Use `--region` (`na`, `emea`, `apac`, `uat`), `--auth-url`, or `WS1_AUTH_URL` for a custom token endpoint. Tokens are refreshed automatically before expiry.

**3. Verify config:**

```bash
ws1 config
```

Configuration is stored at `~/.config/ws1/config.json`. Run `ws1 logout` to clear credentials while keeping server settings, or `ws1 logout --all` to remove the config file.

## Usage

```
ws1 <group> <subgroup> <operation> [flags]
```

Commands are organised by API group and resource subgroup:

| Group | Description |
|-------|-------------|
| `mam` | Mobile Application Management (V1, V2) |
| `mcm` | Mobile Content Management (V1) |
| `mdm` | Mobile Device Management (V1–V4) |
| `mem` | Mobile Email Management (V1) |
| `system` | System & Administration (V1–V3) |

All commands output pretty-printed JSON by default (use `--raw` for raw output). Operations that accept a request body support inline JSON (`--body '{"a":1}'`), files (`--body @payload.json`), or stdin (`--body -`). Pass `--dry-run` to any API operation to print the resolved HTTP request without making network calls (`Authorization` is redacted; the request body is printed in full).

### Examples

```bash
ws1 mdm devices get-search --platform Android
ws1 mdm devices get-search-v2 --platform Apple --pagesize 50
ws1 mdm profiles put-profileuuid --profileuuid <uuid> --body @profile.json --dry-run
ws1 mam apps get-search
ws1 system organization-groups get-search
```

### Global flags

| Flag | Env var | Description |
|------|---------|-------------|
| `--server` | `WS1_SERVER` | Server hostname override |
| `--token` | `WS1_TOKEN` | Bearer token override (disables auto-refresh) |
| `--tenant` | `WS1_TENANT` | `aw-tenant-code` header override |
| `--raw` | | Print raw body without JSON pretty-printing |
| `-v, --verbose` | | Log HTTP request and response metadata to stderr |
| `--timeout` | | HTTP request timeout (default `30s`) |

## Development

**Fetch official UEM specs and regenerate CLI descriptors:**

```bash
make fetch-specs SPEC_VERSION=2607   # download specs from euc-dev/ws1-uem-apis into specs/uem/
make gen                             # regenerate internal/cli/gen/ from specs/manifest.json
```

**Test and build:**

```bash
make vet
make test
make build
```
