### 0 — Purpose
These rules ensure maintainability, safety, and developer velocity.
**MUST** rules are enforced by CI/review; **SHOULD** rules are strong recommendations; **CAN** rules are allowed without extra approval.

---

### 1 — Project Conventions

- **Module path**: `gothreads`
- **Env var prefix**: `GOTHREADS_`
- **Go version**: 1.24
- **Build tags**: `dev` for development builds, `integration` for integration tests
- **Test naming**: `TestIntegration*` for integration tests, `TestUnit*` for unit tests

---

### 2 — Before Coding
- **BP-1 (MUST)** Ask clarifying questions for ambiguous requirements.
- **BP-2 (MUST)** Draft and confirm an approach before writing code.

---

### 3 — Code Style
- **CS-1 (MUST)** Enforce `gofumpt`, `go vet`
- **CS-2 (MUST)** Avoid stutter in names: `package store; type Store` (not `StoreStore`).
- **CS-5 (MUST)** Use input structs for functions receiving more than 2 arguments. Input contexts should not get in the input struct.
- **CS-6 (MUST)** Use `fmt.Sprintf` for building URLs/strings with variables — not `+` string concatenation.
- **CS-7 (MUST)** Keep comments to a minimum. Only comment code that is genuinely obscure; no doc comments on interfaces, types, functions, templ components, SQL queries or migrations restating what the code does or how it is used. Generated code and directives (`//go:build`, `//go:embed`, `-- +goose`, `-- name:`) are exempt.

---

### 4 — Errors
- **ERR-1 (MUST)** Wrap with `%w` and context: `fmt.Errorf("open %s: %w", p, err)`.
- **ERR-2 (MUST)** Use `errors.Is`/`errors.As` for control flow; no string matching.
- **ERR-3 (MUST)** Error strings should use `failed to ...` wording when adding operation context, not terse forms like `create ...`, `parse ...`, or `set ...`.

---

### 5 — Testing
- **T-1 (MUST)** Table-driven tests; deterministic and hermetic by default.
- **T-4 (MUST)** Disable CGO for all builds and tests: `CGO_ENABLED=0`.
- **T-5 (MUST)** In tests, use `t.Context()` as the base context instead of `context.Background()`. Derive cancel/timeout contexts from `t.Context()`.
- **T-6 (MUST)** Test files should start with test functions at the top; helper functions, helper types, and test fixtures belong at the bottom of the file.
- **T-7 (MUST)** Use mockery-generated mocks + typed expecters (`mock.EXPECT().Method(...)`) in unit tests. Do not use `mock.On("Method", ...)` directly in test bodies, and do not hand-roll `EXPECT()`/expecter structs—add the interface to `.mockery.yaml` and run `mockery` (or `task generate`).
- **T-8 (MUST)** Use blank lines to separate setup, actions, and assertions in tests where helpful. In longer tests, separate distinct scenarios or steps; keep each action with its immediate error check.

---

### 6 — Logging & Observability
- **OBS-1 (MUST)** Structured logging (`slog`) with levels and consistent fields.

---

### 7 — Frontend & Templates

### HTML Templates
- **FE-1 (MUST)** Use HTMX for frontend interactivity; return HTML fragments from handlers.
- **FE-2 (MUST)** Use Tailwind CSS for styling; no custom CSS files unless absolutely necessary.
- **FE-4 (SHOULD)** Return semantic HTML; use proper elements (`<button>`, `<nav>`, `<main>`, etc.).

### HTMX Usage
- **HTMX-1 (MUST)** Use `hx-get`, `hx-post`, etc. for AJAX requests.
- **HTMX-2 (MUST)** Return HTML fragments that swap into the DOM; no JSON responses for HTMX requests.
- **HTMX-3 (MUST)** Use `hx-ext="json-enc"` on `<body>` for structured data POSTs/PUTs. Requires `json-enc.js` loaded after `htmx.min.js`.

### Alpine.js
- **ALP-1 (MUST)** All client-side interactivity is declarative Alpine.js (`x-data`, `x-show`, `x-model`, `@click`, `$dispatch`, `$refs`, `x-cloak`). No hand-written vanilla JS; no `document.querySelector`, no `onclick=""` attributes, no inline `<script>` with business logic.
- **ALP-2 (MUST)** There is no `static/js/app.js`. Vendored JS: `htmx.min.js`, `json-enc.js`, `alpine.min.js` (with `defer`).
- **ALP-3 (MUST)** Add `x-cloak` to all elements using `x-show`; ensure `[x-cloak] { display: none !important; }` is in CSS if needed.

### Tailwind CSS
- **TW-1 (MUST)** Use Tailwind utility classes for all styling.
- **TW-2 (MUST)** All CSS custom properties must be registered in the `@theme {}` block in `static/css/input.css`. Use the resulting utility names (e.g. `bg-background`, `text-foreground`, `bg-primary`) — **never** use arbitrary value syntax (`bg-[#fff]`, `bg-[var(--color-background)]`, `p-[13px]`, etc.). If a value isn't a standard Tailwind scale and isn't in `@theme {}`, add it to `@theme {}` first.

### Request Validation
- **VAL-1 (MUST)** Use `go-playground/validator/v10` in handlers to validate decoded request bodies. Validation is the handler's responsibility — services receive already-valid data.
- **VAL-2 (MUST)** One shared `*validator.Validate` instance created in `server.go` with `RegisterTagNameFunc` (uses JSON key names in error messages), passed to all handlers via constructors.
- **VAL-3 (MUST)** On validation failure: return HTTP 400 and render the shared `FormErrors(errs validator.ValidationErrors)` templ component — no raw `http.Error` strings.

### Component Structure
- **COMP-1 (MUST)** Handler functions should return `templ.Component` from `a-h/templ`.

### Color Palette — "Sherbet"
- Primary: Sherbet orange `#FF9A4D` (primary buttons, logo chip, active tab)
- Ink: Deep plum `#3A1F3D` (text, outlines, hard shadows in light mode)
- Background: `#FFF4EC` light / `#221726` dark; cards `#FFFFFF` / `#2F2134`
- Accent: Bubblegum `#FFA3CF` (stickers, AI badge)
- Secondary: Mint `#B4EBC4` (active nav pill, "fresh" fills)
- Info: Periwinkle `#A9C1FF`
- Highlight: Butter `#FFE380` (fact tiles, empty-state stickers)
- Fonts: Fredoka for headings, buttons and the outfit sentence (`font-display`); Nunito for body text (`font-sans`). Both are self-hosted in `static/vendor` and preloaded in the base layout.
- **Rules:**
  - Text on any pastel fill (`primary`, `accent`, `secondary`, `info`, `highlight`, `cat-*`) uses `text-ink`, which stays dark in both themes. Never `text-white` on orange; never `text-foreground` on a pastel (it turns cream in dark mode).
  - Shadows are hard offsets with no blur (`shadow-card`, `shadow-btn`, `shadow-sm`, …), coloured by `--color-shadow` so dark mode can recolour them.
  - Card tilt only through the `.card-tilt` grid class (wardrobe, home, outfits grids); never on forms, modals or item detail. Tilt stops under `prefers-reduced-motion`.
  - `TestUnitThemeTokens` (`internal/transport/http/views/theme_test.go`) fails on undefined colour tokens, arbitrary values, inline colour styles, raw palette colours and light text on pastels.
- **Utility names:** `bg-background`, `bg-card`, `bg-surface`, `text-foreground`, `text-muted-foreground`, `text-ink`, `border-border`, `bg-primary`, `bg-accent`, `bg-secondary`, `bg-highlight`.

---

### 8 — Tooling Gates
- **G-1 (MUST)** `task lint` passes.
- **G-2 (MUST)** `task unit:tests` and `task integration:tests` passes with project config.

---

### 9 — Toast Notifications
- Toasts are out-of-band fragments: render `components.Toast(msg, components.ToastSuccess)` (or `ToastWithAction`) in the HTMX response, alone or `templ.Join`ed with the swapped fragment. It replaces `#toast-container` in the base layout via `hx-swap-oob`.
- Use the `response` helpers (`ErrorWithToast`, `SuccessWithToast`, `SuccessWithToastAction`, `WarningWithToast`) for toast-only responses. `ErrorWithToast` sets `HX-Reswap: none` so the target is left alone.
- For a toast after a redirect (`HX-Redirect`), call `flash.Set(w, r, flash.Message{...})` (`internal/transport/http/flash`). The flash middleware reads the cookie on the next full-page GET and the base layout renders it through `components.FlashToast`.
- New flash kinds: add the `Kind` and its ID count in `flash.go`, and its message in `components/toast.go` (`flashToastFor`). Never put message text in the cookie.
- Never write custom JS `showToast()` functions.

---

### 10 — Pull Requests
- **PR-1 (MUST)** PRs that change UI include screenshots of every affected page (light mode, 1440px wide), uploaded as attachments to a PR comment or the PR body. Retake them whenever a later commit changes the UI, and replace the stale images instead of appending new ones.
- **PR-2 (MUST)** Seed realistic data before taking screenshots: items with images, outfits with several items, and populated calendar days. Never screenshot empty states, emoji placeholders or `Keyboard Tee 185332.173`-style test data unless the empty state is the change.
- **PR-3 (SHOULD)** Look at each screenshot before posting it. If it shows broken layout, stray text or truncated labels, fix the UI first.
- **PR-4 (CAN)** Use `fj` for PR status, comments and edits. Upload attachments with `POST /api/v1/repos/{owner}/{repo}/issues/comments/{id}/assets` using the `fj` token.
- **PR-5 (MUST)** Update a branch by rebasing onto `main`, never by merging `main` in. Push the rebased branch with `git push --force-with-lease`.
