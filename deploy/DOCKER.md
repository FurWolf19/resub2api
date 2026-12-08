# ReSub2API Docker Image

ReSub2API is an AI API Gateway Platform for distributing and managing AI product subscription API quotas.

## Quick Start

```bash
docker run -d \
  --name sub2api \
  -p 8080:8080 \
  -e DATABASE_URL="postgres://user:pass@host:5432/sub2api" \
  -e REDIS_URL="redis://host:6379" \
  njmlp/resub2api:v0.2.28
```

## Docker Compose

```yaml
version: '3.8'

services:
  sub2api:
    image: njmlp/resub2api:v0.2.28
    ports:
      - "8080:8080"
    environment:
      - DATABASE_URL=postgres://postgres:postgres@db:5432/sub2api?sslmode=disable
      - REDIS_URL=redis://redis:6379
    depends_on:
      - db
      - redis

  db:
    image: postgres:15-alpine
    environment:
      - POSTGRES_USER=postgres
      - POSTGRES_PASSWORD=postgres
      - POSTGRES_DB=sub2api
    volumes:
      - postgres_data:/var/lib/postgresql/data

  redis:
    image: redis:7-alpine
    volumes:
      - redis_data:/data

volumes:
  postgres_data:
  redis_data:
```

## Startup and Database Recovery

ReSub2API runs database migrations while starting. PostgreSQL may still be
recovering briefly after a host or Docker daemon restart. The application
retries transient PostgreSQL startup and connection errors with bounded
exponential backoff, then continues startup when the database is ready.
Permanent errors such as invalid credentials, migration checksum mismatches,
SQL errors, and incompatible data fail immediately.

The Compose deployment also checks PostgreSQL readiness with both `pg_isready`
and a simple SQL query. `depends_on: condition: service_healthy` helps order a
fresh Compose start, but application-level retries are still required when
Docker restores existing containers after a host restart.

## Environment Variables

| Variable | Description | Required | Default |
|----------|-------------|----------|---------|
| `DATABASE_URL` | PostgreSQL connection string | Yes | - |
| `REDIS_URL` | Redis connection string | Yes | - |
| `PORT` | Server port | No | `8080` |
| `GIN_MODE` | Gin framework mode (`debug`/`release`) | No | `release` |

## Gateway Limits and Model Alias Fallback

### Per-request token ceiling

`GATEWAY_MAX_TOKENS_PER_REQUEST` (default `5000000`) caps the total tokens a
single usage report may consume. When a report exceeds the ceiling, the request
still succeeds but billing is skipped: the actual charge is recorded as zero
while the usage row keeps the standard billed amount for reconciliation, and
account-level statistics cost is zeroed so one runaway report cannot inflate
account totals. A warning is logged for audit. Set the value to `0` to disable
the ceiling.

### Antigravity legacy opus 4.5 alias fallback

`GATEWAY_ANTIGRAVITY_MODEL_ALIAS_FALLBACK` (default `true`) sends the two legacy
opus 4.5 aliases (`claude-opus-4-5-thinking`, `claude-opus-4-5-20251101`) using
the requested name first. Accounts that can only serve 4.5 succeed on that first
attempt without a retry. Accounts that can only serve 4.6, where the old alias is
no longer accepted upstream, succeed through the single `404` retry with the
mapped target. Set it to `false` to send the mapped target directly and keep the
previous behavior.

Upstream `404` responses on Antigravity Claude requests are now returned to the
client as `404` instead of being wrapped as `502`. This applies to every model,
not only the legacy aliases.

### Upstream gzip request bodies

`GATEWAY_UPSTREAM_GZIP_REQUEST_HOSTS` (default empty) lists upstream hosts whose
replayable JSON request bodies are gzip-compressed. Comma-separate exact hosts or
`*.example.com` wildcards. Empty disables compression.

## Supported Architectures

- `linux/amd64`
- `linux/arm64`

Check the published `njmlp/resub2api` manifest for the tag you deploy; the fork does not guarantee that every tag includes both architectures.

## Tags

Pin an explicit version tag in deployment files instead of tracking a floating tag.

- `v0.2.28` - Current
- `v0.2.27` - Previous

## Links

- [GitHub Repository](https://github.com/FurWolf19/resub2api)
- [Documentation](https://github.com/FurWolf19/resub2api#readme)
