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

---

### 4 — Errors
- **ERR-1 (MUST)** Wrap with `%w` and context: `fmt.Errorf("open %s: %w", p, err)`.
- **ERR-2 (MUST)** Use `errors.Is`/`errors.As` for control flow; no string matching.

---

### 5 — Testing
- **T-1 (MUST)** Table-driven tests; deterministic and hermetic by default.
- **T-4 (MUST)** Disable CGO for all builds and tests: `CGO_ENABLED=0`.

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
- **TW-2 (MUST)** All CSS custom properties must be registered in the `@theme {}` block in `static/css/input.css`. Use the resulting utility names (e.g. `bg-background`, `text-foreground`, `bg-primary`) — **never** use arbitrary value syntax (`bg-[#fff]`, `bg-[var(--color-canvas)]`, `p-[13px]`, etc.). If a value isn't a standard Tailwind scale and isn't in `@theme {}`, add it to `@theme {}` first.

### Request Validation
- **VAL-1 (MUST)** Use `go-playground/validator/v10` in handlers to validate decoded request bodies. Validation is the handler's responsibility — services receive already-valid data.
- **VAL-2 (MUST)** One shared `*validator.Validate` instance created in `server.go` with `RegisterTagNameFunc` (uses JSON key names in error messages), passed to all handlers via constructors.
- **VAL-3 (MUST)** On validation failure: return HTTP 400 and render the shared `FormErrors(errs validator.ValidationErrors)` templ component — no raw `http.Error` strings.

### Component Structure
- **COMP-1 (MUST)** Handler functions should return `templ.Component` from `a-h/templ`.

### Color Palette — "Sunday Laundry"
- Primary: Tangerine (saturated real-orange-peel)
- Text: Deep Plum (warm dark, not black)
- Background light: Cream (warm off-white)
- Background dark: Warm Cocoa (soft brown, not cold grey)
- Secondary: Pistachio (cool-warm harmony)
- Accent: Bubblegum pink (AI badges, favorites)
- Info: Denim blue (soft link-blue)
- **Semantic tokens** switch via `[data-theme]` attribute: `bg-background`, `bg-surface`, `text-foreground`, `text-muted`, `border-border`, `bg-primary`, `bg-accent`, `text-secondary`

---

### 8 — Tooling Gates
- **G-1 (MUST)** `task lint` passes.
- **G-2 (MUST)** `task unit:tests` and `task integration:tests` passes with project config.

---

### 9 — Toast Notifications
- Use `HX-Trigger` response header pattern: server sets `HX-Trigger: {"add-toast": {"message": "...", "type": "success"}}`.
- Alpine toast component in base layout listens via `@add-toast.window`.
- Never write custom JS `showToast()` functions.
