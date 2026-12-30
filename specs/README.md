# Workspace ONE API Specifications

`manifest.json` declares the official Omnissa Workspace ONE UEM Swagger 2.0 specs compiled into CLI commands by `cmd/gen_cli`.

The raw `specs/uem/*.json` files are intentionally gitignored (they are fetched on demand from [`euc-dev/ws1-uem-apis`](https://github.com/euc-dev/ws1-uem-apis) and contain upstream example strings that trigger GitHub secret scanning).

To fetch or refresh specs locally before running `make gen`:

```bash
make fetch-specs SPEC_VERSION=2607
make gen
```
