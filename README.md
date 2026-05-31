# Directory AI Catalog / Agent Finder PoC

This repository is a small external Agent Finder facade for Directory. It keeps
Directory as the source of truth and exposes Directory-backed OASF records as
AI Catalog-compatible JSON.

The PoC currently has two stages:

- connect to one or more Directory sources
- read Directory records with the Go client
- convert OASF records to AI Catalog entries with a pluggable converter
- expose `GET /agents`
- expose `POST /search` with local LLM query translation

No Directory core changes are required.

## Architecture

```text
Directory source: local
        |
        | context local, insecure gRPC
        v
External Agent Finder facade
        ^
        | context prod, OIDC token cache
        |
Directory source: prod
        |
        v
GET /agents root catalog
        |
        +-- nested catalog: local
        +-- nested catalog: prod

POST /search
        |
        +-- local LLM planner
        +-- Directory SearchCIDs
        +-- PullBatch / LookupBatch
        +-- flat Agent Finder results
```

For more detail on package responsibilities and request flows, see
[`docs/architecture.md`](docs/architecture.md).

## Run

Start a local Directory daemon in another terminal:

```sh
dirctl daemon start
```

Run the facade:

```sh
go run ./cmd/agent-finder
```

Fetch AI Catalog output:

```sh
curl http://localhost:8080/agents | jq .
```

Fetch more records per source:

```sh
curl 'http://localhost:8080/agents?limit=25' | jq .
```

Defaults:

- `AGENT_FINDER_DIRECTORY_ADDRESS=localhost:8888`
- `AGENT_FINDER_HTTP_ADDRESS=:8080`
- `AGENT_FINDER_LOG_LEVEL=info`
- `AGENT_FINDER_PLANNER_URL=http://localhost:11434`
- `AGENT_FINDER_PLANNER_MODEL=llama3.2`
- `/agents` pulls at most 10 records per Directory source unless `limit` is set

`AGENT_FINDER_DIRECTORY_ADDRESS` must point at the Directory gRPC API. For a
local `dirctl daemon start`, that is usually `localhost:8888`. Do not point it
at the Agent Finder HTTP port (`localhost:8080`) or the local OCI/Zot registry
port (`localhost:5555`).

## Multiple Directory Sources

For multi-source mode, use the existing dirctl client context config. Agent
Finder does not read or store access tokens directly; OIDC contexts use the
Directory client token cache created by `dirctl auth login`.

Example `~/.config/dirctl/config.yaml`:

```yaml
current_context: local
contexts:
  local:
    server_address: localhost:8888
    auth_mode: insecure
  prod:
    server_address: prod.example.com:443
    auth_mode: oidc
    oidc_issuer: https://issuer.example.com
```

Run with both sources:

```sh
AGENT_FINDER_DIRECTORY_CONTEXTS=local,prod go run ./cmd/agent-finder
```

Run with debug logging:

```sh
AGENT_FINDER_LOG_LEVEL=debug \
AGENT_FINDER_DIRECTORY_CONTEXTS=local,prod \
go run ./cmd/agent-finder
```

Use a non-default context file:

```sh
AGENT_FINDER_DIRECTORY_CONFIG_PATH=/path/to/config.yaml \
AGENT_FINDER_DIRECTORY_CONTEXTS=local,prod \
go run ./cmd/agent-finder
```

The `/agents` response is a root AI Catalog. Each Directory source appears as a
nested `application/ai-catalog+json` entry with inline `data.entries`, which
demonstrates AI Catalog composition while preserving source boundaries.

## Semantic Search

Stage 2 adds Agent Finder-style semantic search:

```text
natural language query
        |
        v
local Ollama-compatible planner
        |
        v
Directory/OASF query fields
        |
        v
Directory SearchCIDs + batch fetch
        |
        v
flat search results
```

`POST /search` uses a local Ollama-compatible planner to translate natural
language into Directory/OASF query fields. Directory remains the search backend;
the service does not prefetch or vector-index all agents.

For example, a request like:

```text
find me a natural language processing agent
```

is planned into a Directory skill/name query such as:

```json
{
  "skill": "*natural*language*processing*",
  "limit": 5
}
```

The planner output is normalized before querying Directory, so space-separated
phrases can match OASF taxonomy paths that use underscores and slashes.

Start a local model:

```sh
ollama serve
```

Then pull the model from another terminal if it is not already available:

```sh
ollama pull llama3.2
```

Run Agent Finder:

```sh
AGENT_FINDER_PLANNER_URL=http://localhost:11434 \
AGENT_FINDER_PLANNER_MODEL=llama3.2 \
AGENT_FINDER_DIRECTORY_CONTEXTS=local,prod \
go run ./cmd/agent-finder
```

Search:

```sh
curl -s http://localhost:8080/search \
  -H 'Content-Type: application/json' \
  -d '{
    "query": {
      "text": "find me a code review agent",
      "type": "application/a2a-agent-card+json"
    },
    "pageSize": 5
  }' | jq .
```

The search response is flat and Agent Finder-style. The `score` field is a
placeholder relevance score for this PoC; it is not a trust, safety, or
compliance rating.

Example response:

```json
{
  "results": [
    {
      "identifier": "urn:ai:agntcy.org:cid:<cid>",
      "displayName": "Code Review Agent",
      "mediaType": "application/a2a-agent-card+json",
      "score": 100,
      "source": "prod"
    }
  ]
}
```

`GET /agents` intentionally returns nested catalogs grouped by Directory source.
`POST /search` intentionally returns a flat result list because search is about
candidate matches, not catalog browsing.

## Stage 1 Conversion Rules

The converter is minimal and based on the AI Catalog/Agent Finder epic mapping:

- Directory CID becomes `urn:ai:agntcy.org:cid:<cid>`
- OASF `name` becomes `displayName`
- OASF `version` becomes `version`
- OASF `description` becomes `description`
- OASF skills, domains, modules, and annotations become `tags`
- single-module records become direct AI Catalog entries
- multi-module records become nested `application/ai-catalog+json` entries
- `mediaType` is used consistently for AI Catalog entries

Trust metadata is intentionally shallow for now. If signature or referrer data
is not fetched, `trustManifest` is omitted.

## Test

```sh
go test ./...
```

## Future Work

- Improve ranking beyond the placeholder relevance score.
- Add richer media type filtering before conversion where possible.
- Add optional trust/referrer mapping into `trustManifest`.
- Add more robust planner guardrails using the OASF taxonomy.
