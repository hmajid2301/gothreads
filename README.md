<p align="center">
  <img src="static/img/gopher/blazer.svg" width="200" alt="Gopher in a plum blazer and yellow trousers">
</p>

# go threads

A self-hosted, privacy-first digital wardrobe. Snap a photo of a piece of clothing, let a local AI model tag it, then build outfits and track what you wear.

<a href="https://forgejo.haseebmajid.dev/hmajid2301/gothreads/releases/download/demo/gothreads-demo.mp4">
  <img src="https://forgejo.haseebmajid.dev/hmajid2301/gothreads/releases/download/demo/gothreads-demo-poster.png" alt="Watch the 2-minute demo" width="800">
</a>

<img src="docs/screens/wardrobe.png" alt="Wardrobe page with category filters and item cards" width="1000">

| | | |
|---|---|---|
| <img src="docs/screens/home.png" alt="Home" width="320"><br>Home: today's outfit and what needs doing | <img src="docs/screens/item.png" alt="Item detail" width="320"><br>Item: wears, cost per wear, wash state | <img src="docs/screens/outfits.png" alt="Outfits" width="320"><br>Outfits, filtered by season and tag |
| <img src="docs/screens/outfit.png" alt="Outfit detail" width="320"><br>Outfit: flat lay, ratings, pieces | <img src="docs/screens/calendar.png" alt="Calendar" width="320"><br>Calendar: logged and planned days | <img src="docs/screens/ask.png" alt="Ask threads" width="320"><br>Ask: chat with the stylist |
| <img src="docs/screens/wishlist.png" alt="Wishlist" width="320"><br>Wishlist, with prices from shop links | <img src="docs/screens/repairs.png" alt="Repairs" width="320"><br>Repairs and what they cost | <img src="docs/screens/sizes.png" alt="Sizes" width="320"><br>Sizes, with per-brand exceptions |
| <img src="docs/screens/wardrobe-dark.png" alt="Wardrobe in dark mode" width="320"><br>Dark mode | <img src="docs/screens/mobile-wardrobe.png" alt="Wardrobe on mobile" width="160"><br>Mobile wardrobe | <img src="docs/screens/mobile-outfit.png" alt="Outfit on mobile" width="160"><br>Mobile outfit |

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

For direct Ollama Cloud access, set `GOTHREADS_AI_BASE_URL=https://ollama.com` (without `/v1`), set `GOTHREADS_AI_API_KEY` from your secret store, and use Cloud model IDs such as `glm-5.3` for text and `gemma4:31b` for vision.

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
| `GOTHREADS_PUBLIC_BASE_URL` | Public origin, e.g. `https://threads.example.com`, used for absolute URLs in share-link previews (Open Graph tags). Falls back to the request host when unset |
| `GOTHREADS_DB_*` | Postgres host, port, user, password and name |
| `GOTHREADS_OAUTH_*` | OIDC issuer URL, client ID, client secret and provider |
| `GOTHREADS_S3_*` | S3 endpoint, keys, bucket and public URL for images |
| `GOTHREADS_AI_*` | AI base URL, vision model and text model |
| `GOTHREADS_REMBG_URL` | Background-removal service |
| `GOTHREADS_EMBED_*` | Image embeddings for visual search (off by default, see below) |
| `GOTHREADS_OTEL_ENDPOINT` | OTLP/HTTP metrics endpoint, e.g. `http://localhost:4318/v1/metrics`. Metrics are off when unset |
| `GOTHREADS_OTEL_LOGS_ENDPOINT` | OTLP/HTTP logs endpoint, e.g. `http://localhost:4318/v1/logs`. When unset, logs go only to stdout |
| `GOTHREADS_OTEL_INTERVAL` | How often metrics are pushed (default `30s`) |
| `GOTHREADS_MCP_*` | MCP server for LLM clients (off by default, see below) |
| `GOTHREADS_PRODUCT_PAGE_WEB_BOT_KEY_PATH` | Path to an Ed25519 private key for Web Bot Auth (auto-generated on first boot when missing). Off when unset |
| `GOTHREADS_PRODUCT_PAGE_WEB_BOT_DIRECTORY_URL` | Public HTTPS URL of the Web Bot Auth signature directory. Off when unset |

### Visual search (optional)

Visual search finds items that look alike: "Looks similar" on item pages, a duplicate warning on drafts, search by photo (the camera button in search and the wardrobe), "Looks like" results in search, look-alikes in the buy check, and fewer near-identical style matches. It needs a local [Ollama](https://ollama.com) with a vision embedding model. Ollama Cloud has no embeddings, so this is separate from `GOTHREADS_AI_*`:

```sh
ollama pull embeddinggemma-2:440m
```

| Variable | Purpose |
|---|---|
| `GOTHREADS_EMBED_BASE_URL` | Ollama base URL, e.g. `http://localhost:11434`. Visual search is off and hidden when unset |
| `GOTHREADS_EMBED_MODEL` | Embedding model; must be a vision tag (default `embeddinggemma-2:440m`) |
| `GOTHREADS_EMBED_DIMS` | Embedding size (default `256`) |
| `GOTHREADS_EMBED_SWEEP_INTERVAL` | How often the background sweep embeds missing covers, up to 200 per run (default `1h`) |

Embeddings are stored as `real[]` and compared in Go, so Postgres needs no extension. New and changed covers are embedded straight away on a single-worker `embed` queue; the sweep catches anything missed, including after an import or a model change. Settings shows how many items are indexed.

### Optional browser fallback for product imports

Product imports read material and care details from page HTML and embedded product data first. On Linux, set `GOTHREADS_PRODUCT_PAGE_CARE_CHROMIUM` and `GOTHREADS_PRODUCT_PAGE_CARE_BWRAP` to absolute paths to Chromium and Bubblewrap to open otherwise empty Materials and Care panels. Install the Playwright driver matching the Go dependency in advance; use `PLAYWRIGHT_CLI_PATH` and `PLAYWRIGHT_NODEJS_PATH` if it is managed by the host rather than installed in the default Playwright cache.

The fallback requires working Linux user namespaces and Chromium sandboxing. Chromium runs in a fresh Bubblewrap network namespace with no direct network access or app credentials. Gothreads fetches allowed browser requests through its public-only product HTTP client, regardless of `GOTHREADS_PRODUCT_PAGE_ALLOW_PRIVATE`. Leave the two paths unset on hosts without this sandbox. Unavailable or unsuccessful rendering leaves the original import intact.

### Shopify Web Bot Auth (optional)

Shopify storefronts throttle anonymous bot traffic and may 429 a server on a datacenter IP. Signing requests with [Web Bot Auth](https://shopify.dev/docs/api/usage/web-bot-auth) identifies gothreads as a registered bot and lifts those limits.

Set both variables to enable it. Gothreads then generates an Ed25519 key on first boot, signs every outgoing product-page request, and serves the public key at `/.well-known/http-message-signatures-directory`.

The one manual step is registering the bot with Shopify:

1. Deploy with both variables set and confirm the directory is reachable:
   ```bash
   curl https://<your-domain>/.well-known/http-message-signatures-directory
   ```
   It returns `200` with a `keys` array and content type `application/http-message-signatures-directory+json`.
2. In your Shopify admin, open **Settings → Users → Security → Web Bot Auth → Add web bot**. Enter a bot name, pick a category, and paste the directory URL. Shopify checks the directory and lists the usable keys.
3. Sign the verification challenge with the same key:
   ```bash
   GOTHREADS_PRODUCT_PAGE_WEB_BOT_KEY_PATH=<key-path> gothreads sign-challenge 'shopify-web-bot-verify-v1|…'
   ```
   Copy the challenge from the form exactly (no trailing newline) and run this as the user that owns the key file. Paste the printed Base64 signature into the Signature field and verify.
4. The registration becomes Active, and signed requests are recognised across all Shopify storefronts.

Registration lives in your own Shopify account, not the store being scraped. If you don't see "Web Bot Auth" under Security, the account needs the "Register and manage web bots" permission. An unsigned directory response is a harmless warning; signing it is optional.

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

### Logs

Set `GOTHREADS_OTEL_LOGS_ENDPOINT` to export structured logs with `service.name=gothreads`. Both stdout and OTLP respect `GOTHREADS_LOG_LEVEL`. If your collector also reads stdout or journald, you may see both copies. In Loki, use the OTLP severity field to find structured AI warnings:

```logql
{service_name="gothreads"} |= "ai outfit naming failed" | severity_text="WARN"
```

## MCP server

Gothreads can expose an [MCP](https://modelcontextprotocol.io) endpoint at `/mcp` so Claude Code, Cursor, pi and other MCP clients can search the wardrobe, plan outfits and log wears for the signed-in user.

`archive_item` archives an item and records where it went (`sold`, `donated`, `gave_away`, `recycled`, `binned`, `lost`, `returned`, `other`), why (`worn_out`, `doesnt_fit`, `not_my_style`, `upgraded`, `damaged`, `other`), the sale price or refund (sold or returned only) and the date it left. On an archived item it changes only the fields you send, and an empty string clears one. `unarchive_item` restores the item and clears all of it. `get_item` and `search_items` return these details as `archive` on archived items, and `search_items` takes `destination` (or `none`) with `archived: true`.

`log_repair` logs a repair, alteration or care job on an item. With `mode: "away"` the item is at repair, so suggestions and fills skip it until it's due back, and the response lists the planned days that include it as `affected_days`. With `mode: "done"` it records finished work. `complete_repair` marks an open repair as collected, with an optional final cost and who did it. `list_open_repairs` lists what's still away, with the item and whether it's overdue. `repair_spend` sums what collected repairs cost in a year, per month and per shop, plus the cost of jobs still away; amounts in other currencies are listed but not added. `get_item` returns the item's `repairs` and every item carries `at_repair`. When the item has a price, `get_item` also returns `net_cost`: the price plus repair costs minus the sale or refund, with `per_wear`, `profit`, and `excluded` notes for amounts in another currency (there's no FX).

`list_collections` lists the user's collections (capsules and item sets) with their active item count. `get_collection` returns one collection's items (with `slot`, `archived` and `draft`) and how many valid outfits its active items make, with rejections by rule. `create_collection`, `add_to_collection` (skips items already in it and returns how many were added) and `remove_from_collection` edit collections. `delete_collection` deletes only the collection and its share links, never its items or outfits. `suggest_outfits_for_day` takes an optional `collection_id` to rank only saved outfits made from that collection's items; it never starts an AI job.

With visual search on, `find_similar_items` returns items that look like a given item and `search_items_by_image` takes a base64 photo (JPEG, PNG or WebP, at most 700 KB decoded) and returns look-alikes, each with a cosine `score`. `search_items` then labels each hit `match: "keyword"` and, for a plain text query of 3+ characters, appends `match: "looks_like"` hits after the keyword ones. With it off, the two tools aren't listed.

`list_colour_overrides` lists the user's colour pair overrides with the built-in level each one replaces. `set_colour_override` marks a swatch pair (`a`, `b`) as `fine` or `clash`, and `remove_colour_override` goes back to the built-in rule. Overrides affect outfit counts and gaps; only the top–bottom pair is checked, and two patterns (Pattern or Stripes) can't be overridden.

`get_outfit_gaps` lists the single pieces you don't own that would unlock the most new outfits (`limit` 1–20, default 5). Pass `collection_id` to count only that collection's active members as owned. Each row has a `key`, `name`, `slot`, `swatch`, `formality`, `new_outfits`, `also_works_in` (other swatches with the same count), `wanted` and the AI `reason`, plus `ranking: {stale, ranked_at}` when a saved AI ranking exists. It never starts an AI ranking. `add_to_wishlist` takes an optional `swatch` and `formality`, and `list_wishlist` returns them with `new_outfits` (and `new_outfits_upper_bound` when the want has no formality) for tops, bottoms, shoes and dresses.

`list_insights` returns the Insights inbox cards, most urgent first (`cold_snap`, `stuck_wash`, `repair_due`, `high_cpw`, `never_worn`, `spend_spike`; at most 2 per rule and 7 in total), each with a `key`, `rule`, `headline`, `evidence`, `action_label` and, for link actions, `action_href`. Cards marked done, snoozed or dismissed in the app are left out. It's read-only.

| Variable | Purpose |
|---|---|
| `GOTHREADS_MCP_ENABLED` | `true` to mount `/mcp` (default `false`) |
| `GOTHREADS_MCP_RESOURCE_URL` | Public URL of the endpoint, e.g. `https://threads.example.com/mcp` |
| `GOTHREADS_MCP_AUDIENCES` | Comma-separated token audiences to accept (default: the resource URL) |
| `GOTHREADS_MCP_READ_SCOPE` | Scope needed for any access (default `gothreads:read`) |
| `GOTHREADS_MCP_WRITE_SCOPE` | Extra scope needed for write tools (default `gothreads:write`) |

Security model:

- Bearer tokens only. Browser cookies are ignored, and the route sits outside the web session middleware.
- Tokens must be signed by `GOTHREADS_OAUTH_ISSUER_URL`, be unexpired, and carry an allowed `aud`. Tokens issued to the web login client are rejected unless you add its client ID to `GOTHREADS_MCP_AUDIENCES`.
- The token `sub` must belong to an existing Gothreads account. MCP never creates accounts, so sign in to the web app once first.
- Every tool runs as that user through the same Postgres row-level security as the web app, so it can only see or change what the user can in the UI.
- Without the write scope, write tools (`log_wear`, `create_outfit`, `set_calendar_day`, `clear_calendar_day`, `add_to_wishlist`, `set_favourite`, `archive_item`, `unarchive_item`, `set_item_formality`, `set_item_pattern`, `log_repair`, `complete_repair`, `create_collection`, `add_to_collection`, `remove_from_collection`, `delete_collection`) return an error. Nothing can delete items, outfits or repairs.
- Clients discover the authorization server from `/.well-known/oauth-protected-resource/mcp` (RFC 9728).

Requires an OIDC provider that issues JWT access tokens with an `aud` and a `scope` (or `scp`) claim.

## Gopher art

The gophers (logo, login, empty states and 404 page) are SVGs in `static/img/gopher/`. `blazer.svg` is the main logo; the favicon is `static/favicon.svg`.
