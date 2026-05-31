# Architecture Notes

This project is an external Agent Finder facade for Directory. Directory remains
the source of truth for records, while this service presents those records in
AI Catalog and Agent Finder shapes.

## Request Paths

```text
GET /agents
  Directory contexts
    -> SearchCIDs
    -> PullBatch / LookupBatch
    -> OASF to AI Catalog converter
    -> root AI Catalog with one nested catalog per Directory source
```

```text
POST /search
  natural language request
    -> local Ollama planner
    -> Directory query fields
    -> SearchCIDs
    -> PullBatch / LookupBatch
    -> OASF to AI Catalog converter
    -> flat Agent Finder-style search results
```

## Package Map

- `cmd/agent-finder`: process entrypoint, environment parsing, logger setup, and dependency wiring.
- `internal/catalog`: minimal AI Catalog response structs.
- `internal/converter`: pluggable conversion from Directory records to AI Catalog entries.
- `internal/directory`: Directory client source abstraction, context loading, multi-source fan-out, and batch fetches.
- `internal/planner`: local LLM-backed natural language to Directory query planner.
- `internal/search`: Agent Finder-style search request and response structs.
- `internal/server`: HTTP handlers for `/agents`, `/search`, and `/.well-known/ai-catalog.json`.

## Design Choices

Directory is queried first by CID. The service then uses `PullBatch` and
`LookupBatch` so that only the top N matched records are fetched from each
source. The default limit is intentionally small to avoid pulling an entire
production Directory instance during demos.

`GET /agents` preserves source boundaries with nested catalogs. This makes the
AI Catalog composition feature visible:

```text
Root catalog
  - daemon Directory catalog
  - prod Directory catalog
```

`POST /search` returns a flat result list because search results are ranked
candidates rather than browsable catalog structure.

The local LLM planner is deliberately outside Directory. It converts a user
phrase such as `find me a natural language processing agent` into a Directory
query like `skill=*natural*language*processing*`. Directory still performs the
actual search.

## Trust Boundaries

The service does not store credentials. For remote OIDC Directory sources, it
uses the Directory Go client's existing dirctl context and token-cache behavior.

The `score` field in search results is a placeholder relevance score. It is not
a trust, safety, verification, or compliance score.
