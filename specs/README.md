# Workspace ONE API Specifications

`manifest.json` declares the official Omnissa Workspace ONE UEM Swagger 2.0 specs compiled into CLI commands by `cmd/gen_cli`.

`command_map.json` is the generated command-name stability lockfile mapping each unique API operation (`METHOD /path@vN`) to its CLI command (`<group> <subgroup> <use>`). Existing entries stay locked across spec upgrades so command names don't silently break when new endpoints are added; entries for endpoints removed from upstream specs are pruned on regeneration.

The raw `specs/uem/*.json` files are intentionally gitignored (they are fetched on demand from [`euc-dev/ws1-uem-apis`](https://github.com/euc-dev/ws1-uem-apis) and contain upstream example strings that trigger GitHub secret scanning).

To fetch or refresh specs locally before running `make gen`:

```bash
make fetch-specs SPEC_VERSION=2607
make gen
```
