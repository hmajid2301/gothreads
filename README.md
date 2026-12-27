<p align="center">
  <img src="static/img/gopher/blazer.svg" width="200" alt="Gopher in a plum blazer and yellow trousers">
</p>

# go threads

A self-hosted digital wardrobe. Photograph your clothes, let an AI model tag them, then build outfits, plan what to wear and see what you actually wear.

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

## What it does

- Add an item from a photo or a shop link. The background is removed with rembg, and a vision model suggests the name, category, colour and brand.
- Combine items into outfits. The AI can suggest, rate and name outfits.
- Log what you wore and plan days ahead on the calendar, with the weather forecast.
- Track washing, repairs and alterations, cost per wear and your usual sizes.
- Keep a wishlist. It also shows which single pieces would add the most outfits to your wardrobe.
- Ask the stylist what to wear. It sees your wardrobe, calendar, wishlist and the week's weather, but not your photos.
- Pack for trips, group items into collections, share outfits by link, and export your data.
- Find look-alike items and search by photo, if you turn on visual search.
- Let MCP clients such as Claude Code use your wardrobe.

Your photos and data stay on your server. AI features need an OpenAI-compatible endpoint such as Ollama. Without one, they are turned off.

## Tech stack

Go, PostgreSQL with [sqlc](https://sqlc.dev/), and [River](https://riverqueue.com/) for background jobs. The UI uses [templ](https://templ.guide/), HTMX, Alpine.js and Tailwind CSS. Images go to S3-compatible storage ([Garage](https://garagehq.deuxfleurs.fr/) locally). Sign-in uses any OIDC provider. Development uses Nix, Taskfile and Playwright.

## Development

You need Nix with flakes and Docker.

```bash
git clone https://forgejo.haseebmajid.dev/hmajid2301/gothreads
cd gothreads
cp .env.example .env
nix develop -c task dev
```

`task dev` starts Postgres, Garage, rembg and a mock OAuth server in Docker, runs the migrations, and serves the app with live reload at `http://localhost:9090`.

On the mock login page, enter any username and these claims:

```json
{
  "email": "test@example.com",
  "name": "Test User"
}
```

For sample data, run `task seed` (add `SEED_YEAR=1` for a year of wears) and sign in with the email `seed@example.com`.

For AI features, run `task docker:ai` to start Ollama, or point `GOTHREADS_AI_BASE_URL` at your own server. Then set `GOTHREADS_AI_VISION_MODEL` and `GOTHREADS_AI_TEXT_MODEL` to models you have pulled. For Ollama Cloud, set the base URL to `https://ollama.com` (without `/v1`) and set `GOTHREADS_AI_API_KEY`.

Run `task --list` to see the other tasks: tests, lint, migrations and code generation. CI runs `task generate` and fails if it changes any files, so commit what it generates.

## Configuration and deployment

All settings are `GOTHREADS_*` environment variables. `.env.example` has working values for local development, and [`internal/config/config.go`](internal/config/config.go) lists every option with its default.

The flake provides a package, a container image and a NixOS module (`nixosModules.default`). The [author's deployment](https://forgejo.haseebmajid.dev/hmajid2301/nixicle/src/branch/main/modules/aspects/services/gothreads.nix) is a worked example. It uses Pocket ID for sign-in, Garage for storage, Ollama Cloud for AI and a local Ollama for visual search, with MCP and Shopify Web Bot Auth turned on.

Some features are optional and stay off until you set their variables:

- Visual search: `GOTHREADS_EMBED_BASE_URL` pointing at a local Ollama with `embeddinggemma-2:440m`. Ollama Cloud has no embeddings.
- OpenTelemetry metrics and logs: `GOTHREADS_OTEL_ENDPOINT` and `GOTHREADS_OTEL_LOGS_ENDPOINT`. `GET /health` checks the database and reports the job backlog either way.
- Browser fallback for product imports: `GOTHREADS_PRODUCT_PAGE_CARE_CHROMIUM` and `GOTHREADS_PRODUCT_PAGE_CARE_BWRAP`. Chromium runs inside a Bubblewrap sandbox with no network of its own.
- [Shopify Web Bot Auth](https://shopify.dev/docs/api/usage/web-bot-auth): `GOTHREADS_PRODUCT_PAGE_WEB_BOT_KEY_PATH` and `GOTHREADS_PRODUCT_PAGE_WEB_BOT_DIRECTORY_URL`. Signed requests are not rate-limited like anonymous bots. To register the bot with Shopify, run `gothreads sign-challenge '<challenge>'` to sign the verification challenge.

## MCP server

Set `GOTHREADS_MCP_ENABLED=true` and `GOTHREADS_MCP_RESOURCE_URL` to serve an [MCP](https://modelcontextprotocol.io) endpoint at `/mcp`. Claude Code, Cursor, pi and other clients can then search the wardrobe, plan outfits and log wears for the signed-in user. Each tool describes its inputs to the client.

Read tools: `search_items`, `search_items_by_image`, `find_similar_items`, `get_item`, `list_outfits`, `get_outfit`, `get_calendar`, `suggest_outfits_for_day`, `list_wishlist`, `get_outfit_gaps`, `list_open_repairs`, `repair_spend`, `list_collections`, `get_collection`, `list_colour_overrides`, `list_insights`, `get_taste_profile`, `get_import`. The two image tools appear only when visual search is on.

Write tools: `create_item`, `update_item`, `import_item_from_url`, `log_wear`, `create_outfit`, `update_outfit`, `set_calendar_day`, `clear_calendar_day`, `add_to_wishlist`, `update_wishlist`, `delete_wishlist`, `set_favourite`, `archive_item`, `unarchive_item`, `set_item_formality`, `set_item_pattern`, `log_repair`, `complete_repair`, `create_collection`, `add_to_collection`, `remove_from_collection`, `delete_collection`, `set_colour_override`, `remove_colour_override`, `update_taste_profile`. No tool deletes items, outfits or repairs.

Security:

- The endpoint takes bearer tokens only. It ignores browser cookies.
- Tokens must be signed by `GOTHREADS_OAUTH_ISSUER_URL`, be unexpired and carry an allowed `aud` (`GOTHREADS_MCP_AUDIENCES`, which defaults to the resource URL). Tokens issued to the web login client are rejected unless you add its client ID to the audiences.
- The token `sub` must match an existing account. MCP never creates accounts, so sign in to the web app once first.
- Tools run as that user under the same Postgres row-level security as the web app.
- All tools need the `gothreads:read` scope. Write tools also need `gothreads:write`. You can rename both with `GOTHREADS_MCP_READ_SCOPE` and `GOTHREADS_MCP_WRITE_SCOPE`.
- Clients find the authorisation server at `/.well-known/oauth-protected-resource/mcp` (RFC 9728).

Your OIDC provider must issue JWT access tokens with an `aud` and a `scope` (or `scp`) claim.

## Gopher art

The gophers on the logo, login page, empty states and 404 page are SVGs in `static/img/gopher/`. `blazer.svg` is the main logo. The favicon is `static/favicon.svg`.
