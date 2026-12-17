<p align="center">
  <img src="static/img/gopher/blazer.svg" width="200" alt="Gopher in a plum blazer and yellow trousers">
</p>

# go threads

A self-hosted, privacy-first digital wardrobe. Snap a photo of a piece of clothing, let a local AI model tag it, then build outfits and track what you wear.

<a href="https://forgejo.haseebmajid.dev/hmajid2301/gothreads/releases/download/demo/gothreads-demo.mp4">
  <img src="https://forgejo.haseebmajid.dev/hmajid2301/gothreads/releases/download/demo/gothreads-demo-poster.png" alt="Watch the 1-minute demo" width="800">
</a>

<img src="docs/screens/wardrobe-light.png" alt="Wardrobe" width="1000">

| Dark | Mobile |
|---|---|
| <img src="docs/screens/wardrobe-dark.png" alt="Wardrobe in dark mode" width="600"> | <img src="docs/screens/wardrobe-mobile.png" alt="Wardrobe on mobile" width="200"> |

## Features

- 📷 **Upload items**: add a photo, and the background is removed automatically.
- 🤖 **AI tagging**: a local vision model suggests the name, category, colour and brand.
- 👕 **Wardrobe**: filter your clothes by category.
- 🧥 **Outfits**: combine items, or ask the AI to suggest or rate an outfit.
- 🔁 **Wear tracking**: log each time you wear something.
- 🌗 **Light and dark mode**: the playful "Sherbet" theme.
- 🔒 **Self-hosted**: your photos and data stay on your server. AI runs locally through Ollama.

## Tech Stack

- **Backend**: Go, PostgreSQL ([sqlc](https://sqlc.dev/)), [River](https://riverqueue.com/) for background jobs
- **Frontend**: [templ](https://templ.guide/), HTMX, Alpine.js, Tailwind CSS
- **Storage**: S3-compatible object storage ([Garage](https://garagehq.deuxfleurs.fr/) locally)
- **AI**: an OpenAI-compatible API, e.g. [Ollama](https://ollama.com/), plus [rembg](https://github.com/danielgatis/rembg) for background removal
- **Auth**: any OIDC provider, e.g. Authentik
- **Dev**: Nix, Taskfile, Playwright for end-to-end tests

## Development

### Prerequisites

- Nix with flakes enabled
- Docker (for Postgres, Garage, rembg and the mock OAuth server)

### Quick Start

```bash
git clone https://gitlab.com/hmajid2301/gothreads
cd gothreads

nix develop
cp .env.example .env

task dev
```

The app runs at `http://localhost:9090`.

For AI tagging, start Ollama with `task docker:ai`, or point `GOTHREADS_AI_BASE_URL` at your own Ollama server. Set `GOTHREADS_AI_VISION_MODEL` and `GOTHREADS_AI_TEXT_MODEL` to models you have pulled.

### Local login

`task dev` starts a mock OAuth server. On its login page, enter any username, and these claims:

```json
{
  "email": "test@example.com",
  "name": "Test User"
}
```

### Common tasks

| Command | What it does |
|---|---|
| `task dev` | Run the app with live reload |
| `task generate` | Regenerate templ, Tailwind CSS, sqlc, mocks and formatting |
| `task lint` | Run golangci-lint |
| `task unit:tests` | Unit tests |
| `task integration:tests` | Integration tests (needs `docker compose up -d --wait`) |
| `task e2e:test` | Playwright end-to-end tests |
| `task migrate:create -- <name>` | New database migration |

CI runs `task generate` and fails if it changes any files, so commit what it generates.

## Configuration

Everything is configured through `GOTHREADS_*` environment variables. `.env.example` has working values for local development.

| Variable | Purpose |
|---|---|
| `GOTHREADS_SERVER_PORT` | Port to listen on (default `9090`) |
| `GOTHREADS_DB_*` | Postgres host, port, user, password and name |
| `GOTHREADS_OAUTH_*` | OIDC issuer URL, client ID, client secret and provider |
| `GOTHREADS_S3_*` | S3 endpoint, keys, bucket and public URL for images |
| `GOTHREADS_AI_*` | AI base URL, vision model and text model |
| `GOTHREADS_REMBG_URL` | Background-removal service |
| `GOTHREADS_OTEL_ENDPOINT` | OTLP/HTTP metrics endpoint, e.g. `http://localhost:4318/v1/metrics`. Metrics are off when unset |
| `GOTHREADS_OTEL_INTERVAL` | How often metrics are pushed (default `30s`) |

### Metrics

With `GOTHREADS_OTEL_ENDPOINT` set, the app pushes OpenTelemetry metrics:

| Metric | What it tells you |
| --- | --- |
| `gothreads.river.backlog{queue,state}` | Jobs available, running, retryable or scheduled |
| `gothreads.river.oldest_job_age{queue,state}` | Seconds since the oldest job was due; alert on `state="available"` |
| `river.work_count`, `river.work_duration_histogram{kind,queue,status}` | Job outcomes and durations (from `otelriver`) |
| `gothreads.http.requests`, `gothreads.http.duration{route,method,status}` | Traffic, errors and latency per route |
| `gothreads.ai.calls`, `gothreads.ai.duration{model,outcome}` | AI provider calls, failures and latency |
| `gothreads.db.pool.*` | Connections by state, pool size and acquire waits |
| `go.*` | Go runtime: goroutines, memory, GC |

`GET /health` pings the database (503 when it is down) and lists the job backlog per queue.

Locally, `docker compose --profile monitoring up -d otelcol` starts a collector that accepts OTLP on `14318` and serves the metrics for Prometheus at `localhost:19464/metrics`.

## Gopher art

The gophers (logo, login, empty states and 404 page) are SVGs in `static/img/gopher/`. `blazer.svg` is the main logo; the favicon is `static/favicon.svg`.
