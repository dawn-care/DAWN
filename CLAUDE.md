# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

DAWN (Daily Awareness and Well-being Navigator) is a dementia-assistance product, developed under the `dawn-care` GitHub org. A caregiver uploads media, configures screen widgets (including messages and reminders), and schedules media; a carepartner (the person with dementia) views that agenda on a paired device. The repo is a monorepo with three independently-run pieces and a folder of code they share:

- `server/` — Go backend (chi router), the only piece talking to Postgres/MinIO/external APIs.
- `caregiver/` — React + TypeScript + Vite web app used by caregivers to manage content.
- `carepartner/` — Expo/React Native app that displays the agenda to the carepartner. The deployment target is a React Native app on an **Android tablet**; the web build is used for local development.
- `shared/` — plain TypeScript rules used by both frontends, so the caregiver's preview matches what the tablet shows. Not an app: it has no `package.json` and nothing runs it on its own. See "Shared code" below.

## Commands

### Root (from repo root, uses `concurrently`)

```bash
npm run dev:caregiver     # backend + caregiver web app together
npm run dev:carepartner   # backend + carepartner app together
npm run dev:backend       # just the Go server
npm run dev:web           # just the caregiver app
npm run dev:mobile        # just the carepartner app
```

### Backend (`server/`)

```bash
cd server
go run cmd/main.go                # run (defaults RUN_MODE=production; see Server startup below)
go build -o main ./cmd            # build
go test ./...                     # all tests
go test ./internal/services/media/...   # one package
go test ./internal/services/media/ -run TestUpload_Photo   # one test
swag init -g ./cmd/main.go -o ./cmd/docs  # regenerate Swagger docs after changing handler annotations
```

Backend tests use `github.com/DATA-DOG/go-sqlmock` (no real DB needed) — see `server/internal/utils/test_helpers.go` for the `SetupMockDB` helper used across `*_test.go` files. Every layer (model, service, controller) typically has its own test file next to it.

### Caregiver web app (`caregiver/`)

```bash
cd caregiver
npm run dev       # vite dev server (localhost:5173)
npm run build     # tsc -b && vite build
npm run lint      # eslint .
```

### Carepartner app (`carepartner/`)

```bash
cd carepartner
npm start                 # expo start
npm run web                # expo start --web
npm run android / ios      # native builds
npm run lint                # expo lint
npm test                    # unit and component tests (Jest + React Native Testing Library)
npm run e2e                 # end-to-end flows (Maestro), against the app installed on an emulator or tablet
```

Carepartner tests live in a `__tests__/` folder inside each feature folder under `carepartner/src/`, never in `carepartner/app/` (files there become routes). End-to-end flows are in `carepartner/.maestro/`. See `carepartner/CLAUDE.md` for details.

### Shared code (`shared/`)

```bash
cd carepartner && npm test      # runs the tests in shared/ too (Jest roots include ../shared)
npm run typecheck:shared        # from the repo root: compiles shared/ with no DOM lib and no framework types (run npm install in carepartner/ first)
```

Tests sit in a `__tests__/` folder inside each feature folder of `shared/`, like the carepartner's. Only the carepartner runs them today; the caregiver imports `@shared` but has no test runner.

### Full stack via Docker

```bash
docker compose -f docker-compose.yml -f docker-compose.dev.yml up --build
```

`docker-compose.yml` is the production-shaped compose (Postgres, MinIO, MinIO init, TLS via autocert, RIT-hosted domain); `docker-compose.dev.yml` overrides it for local dev (`RUN_MODE=dev`, plain HTTP on :8080, no TLS/cert volume, MinIO's API and console published on `127.0.0.1:9000`/`9001`). Production publishes no MinIO ports: the server reaches it inside `app-network`. The database and MinIO passwords (`DB_PASSWORD`, `MINIO_ROOT_USER`, `MINIO_ROOT_PASSWORD`) come from `.env` and Compose refuses to start without them; never hardcode credentials in the compose files (the repo is public). `.env.example` has development values. The `server/Dockerfile` multi-stage build compiles the **caregiver** web app and copies its `dist/` into the final Go image — the Go binary serves that built frontend as static files and serves the API from the same origin in production (see "Static frontend serving" below). The image build also copies `shared/` next to `caregiver/` (as `/frontend/shared`, so a `../shared` import from the caregiver resolves). The tablet app is never bundled into this image; it ships separately as an Android app, built with EAS Build and updated over the air with EAS Update (see `carepartner/README.md`). The image does, however, build the **carepartner web build** (`npx expo export --platform web` in its own stage, with `shared/` next to it the same way, `EXPO_PUBLIC_API_URL` from the same `VITE_API_URL` build arg as the caregiver and `CAREPARTNER_WEB_BASE_URL=/carepartner`) into `/app/carepartner`, only for the caregiver app's screen preview. The compose files pass `VITE_CAREPARTNER_URL` (`https://startup-da.gccis.rit.edu/carepartner/` in production, `http://localhost:8080/carepartner/` in the dev override) so the caregiver build frames it; `npm run dev` in `caregiver/` keeps framing Expo web on `http://localhost:8081` (`.env.development`).

### CI (`.github/workflows/ci.yml`)

Runs on every PR into `canary` or `main`, from the Actions tab ("Run workflow"), and when another workflow calls it. Each part of the repo is its own job: `server` (`go build`, `go vet`, `go test ./...`), `caregiver` (`npm ci`, `npm run lint`, `npm run build`) and `carepartner` (`npm ci`, `npm run lint`, `tsc --noEmit`, `npm test`, `npm run typecheck:shared`). On a PR, the `changes` job skips the jobs for parts it doesn't touch, and a change in `shared/` runs both frontend jobs. A skipped job counts as passing, so filter by job, never with `on.paths`. `source-branch` fails a PR into `main` that doesn't come from `canary`. CI never deploys. CI has nothing running (no Postgres, MinIO or network). A test that needs one of those skips itself when it's missing (like the `MIGRATION_TEST_DSN`, API key and `ffprobe` tests); never skip a test unconditionally — fix it or delete it. The `staff/` app isn't checked yet.

## Backend architecture (`server/internal/`)

Domains such as media, scheduled_items, screen_widgets, user/{caregiver,carepartner,device_pairing}, and auth follow the same four-layer pattern, each in its own subpackage:

```
routes/<domain>/      → chi.Router registration, maps HTTP verb+path to a controller method
controllers/<domain>/ → decodes requests, calls a service through an interface, encodes JSON responses
services/<domain>/    → business logic; talks to *sql.DB (and minio.Client for media) directly with raw SQL
models/<domain>/      → plain structs representing DB rows
```

`services/widgets/{news,weather}` are lookup-only clients for external APIs (no tables), used by `/api/screen`. `/api/widgets/sports/teams` is the only widget route; it retains a route and controller for the team picker.

Controllers depend on a **service interface** defined in the same file as the controller (e.g. `MediaServiceInterface` in `media_controller.go`), not a concrete type — this is what makes controllers unit-testable against mocks. When adding a new endpoint, follow this same route → controller → service → model chain and add tests at the service (sqlmock) and controller (via the interface) layers, matching the existing `*_test.go` siblings.

All wiring happens in `server/cmd/main.go`: services and controllers are constructed there (with real `*sql.DB` and `minio.Client`), then routes are registered onto a single `chi.NewRouter()`. There's no DI framework — just explicit constructor calls in main, grouped by domain (User / Auth / Playback / Screen / Media / Widgets). The API and `server/cmd/migrate` both use `internal/db.Open` for database settings and connection checks. See `server/CLAUDE.md` for migration commands and the current baseline requirement.

### Auth & pairing model

There are two distinct identity flows, not one:

- **Caregiver**: Google OAuth, or an emailed 6-digit code (below). Google OAuth (`POST /api/auth/google` → `auth_service.LoginWithGoogle` verifies the ID token, finds/creates a `Caregiver` row, then `AuthService.StartSession` creates the session; any other login method should end in `StartSession` too, so every login gets the same kind of session). Session cookie (`session`) is validated by `middleware.RequireAuth` (`server/internal/middleware/auth_middleware.go`), which puts the caregiver's user ID on the request context. Only a couple of routes (`/api/me`) are currently wrapped in this middleware — most routes are not yet auth-gated, so don't assume a route is protected just because a session exists elsewhere.
  - **Session lifetime** (`services/auth/session_service.go`): a session lasts 90 days from when it last renewed (`SessionIdleTTL`) and always ends 1 year after login (`SessionAbsoluteTTL`). Only requests through `RequireAuth` renew it (today just `/api/me`, which the caregiver app calls on every page load), and at most once a day (`last_seen_at`) so use is not a database write each time; other API calls don't count as use. The `Session` table stores only the SHA-256 hash of the token (`token_hash`); the raw token exists only in the browser's cookie.
  - **Cookie** (`middleware.SetSessionCookie` / `ClearSessionCookie`, the only place it is built): `HttpOnly`, `SameSite=Strict`, `Secure` unless `RUN_MODE=dev`, and a `Max-Age` equal to the time left, so it survives closing the browser. `RequireAuth` sends it again when a session renews; an unknown or expired session gets 401 and its cookie deleted; a failure checking the session (database down) gets 500 and leaves the cookie, which the caregiver app reads as "couldn't reach the server", not logged out.
  - **Ending sessions**: `POST /api/auth/logout` ends all of that caregiver's sessions on every device (`AuthService.LogoutEverywhere`). It is not behind `RequireAuth`, so a stale cookie still gets a 200 and is cleared, but then nothing else is ended, since an expired or unknown token no longer says whose sessions they are. Deleting a caregiver ends them too, through `Session.user_id`'s `ON DELETE CASCADE` (migration 9), inside `DeleteCaregiver`'s transaction; keep that foreign key.
  - **Email code sign-in** (second login method, for caregivers without a Google account; `services/auth/login_code_service.go`, mail in `services/email/`): `POST /api/auth/email/code` emails a 6-digit code (valid 10 minutes, one use, and a newer code replaces the old one); `POST /api/auth/email/verify` checks it, and `AuthService.LoginWithEmailCode` finds or creates the caregiver by email and ends in `StartSession` like Google does. Email is the key both methods share: `Caregiver.email` is unique ignoring case (migration 10). Google sign-in saves and matches only a trusted email (`GoogleUser.TrustedEmail`: Gmail, or a Google Workspace account's `hd` domain), since Google never re-checks any other address and it may have passed to someone else. With a trusted email, it links to an email caregiver with the same address, but never to one already linked to a different Google account; and if a Google caregiver without a saved email finds an email-only caregiver holding their address (they used email sign-in first), that account is merged in (`MergeEmailCaregiverInto`: carepartners move, the email account and its sessions are deleted). Codes and IPs are stored as HMAC-SHA256 under `LOGIN_CODE_SECRET` (at least 32 characters; no bcrypt, which is not FIPS-approved), limited to 3 codes per email per 15 minutes, 10 per email per day and 10 per IP per hour, 5 wrong guesses burning a code, and 20 wrong guesses per IP per hour across all addresses (`LoginCodeGuess`); a limit answers 429 with `Retry-After` set to when it has room again (when enough of the requests or guesses filling the window have aged out of it, `reopensIn`), not the window's whole length. A code is stored only once the mail server accepts the email (one transaction), so a failed send (502 `EMAIL_SEND_FAILED`) keeps the earlier code and counts nothing; and a right code is used up only once the session exists, so a failure there leaves it usable. `LoginCode`, `LoginCodeRequest` and `LoginCodeGuess` rows older than 24 hours are deleted after a code request goes through (best effort), with no scheduled cleanup. Email sign-in is always on: outside dev the server does not start without a valid mail server (`SMTP_*`, see `.env.example`; the mailer only sends over TLS, in dev too) and the secret (`newLoginCodes` in `main.go`). In dev, an empty `SMTP_HOST` logs the email instead, and an empty secret is replaced by a random one for that run. The client IP is `RemoteAddr`, never `X-Forwarded-For`, so a reverse proxy in front of the server would make every caller share one IP limit. The four auth POST routes go through `middleware.CrossOriginProtection`, which uses the same origins as CORS (`allowedOriginsFor`: the https site in production, the localhost dev servers only in dev). What is stored and who receives it is in `docs/data-inventory.md`.
- **Carepartner device**: no login — it pairs to a caregiver's account via a short pairing code (`POST /api/users/device-pairing/code|verify|status`), then stores its own `carepartnerID` locally (`localStorage` on web, `expo-secure-store` on native — see `carepartner/src/pairing/carepartnerId.ts`, which stores it through `carepartner/src/storage/storage.ts`). All subsequent carepartner API calls are scoped by that ID as a query param/body field, not a session.
  - **Device tokens & pairing (migration 11; routes not yet auth-gated)**: `"DeviceToken"` (`server/internal/migrations/sql/00011_device_tokens.sql`) stores only the SHA-256 `token_hash` (64 hex chars), a `carepartner_id` FK with `ON DELETE CASCADE`, `activated_at`/`last_seen_at`/`revoked_at`, and the partial unique index `DeviceToken_one_active_per_carepartner_idx` enforcing at most one active unrevoked token per carepartner. Migration 11 also adds nullable `"DevicePairing".device_token_id` referencing `"DeviceToken"("id") ON DELETE SET NULL` so each pairing code links to the exact pending token issued with it. `services/auth/device_token_service.go` issues 32-byte `base64.RawURLEncoding` tokens (43 chars, no `=` padding) via `Issue`/`IssueTx` (returning `(id, token, err)`), locks the specific pending `(carepartnerID, tokenID)` `FOR UPDATE` in `Activate`/`ActivateTx` (returning `ErrDeviceTokenNotFound` if it does not belong to `carepartnerID` or is not unactivated and unrevoked), revokes all other unrevoked tokens (active or superseded pending) for that carepartner, and activates it; `Authenticate` throttles `last_seen_at` updates to once per 24 hours; `FindByToken` (returning `ID`, `CarepartnerID`, and `Activated`) and `RevokeForCarepartner` handle pairing status lookup and revocation. `middleware/device_middleware.go` provides `RequireDevice`, `RequireDeviceOrQueryToken`, `RequireCaregiverOrDevice`, and `RequireCaregiverOrDeviceWithQueryToken` (where explicit Bearer or query device tokens take precedence over ambient `session` cookies so local dev caregiver cookies do not shadow tablet tokens), plus `UserID`, `DeviceCarepartnerID`, and `AllowsCarepartner(ctx, carepartnerID, ownerCaregiverID)`. `DevicePairingService` / `DevicePairingController` (`services/user/device_pairing`, `controllers/user/device_pairing`) use `crypto/rand`, enforce a 4 KB request-body cap, and send `Cache-Control: no-store` on `/code` responses: `POST /api/users/device-pairing/code` with `{}` and no Bearer token creates a placeholder carepartner, default `ScreenSettings`, pending `DeviceToken`, and linked `DevicePairing` code in one transaction; with a pending Bearer token it locks `Carepartner` first `FOR UPDATE`, then the pending `DeviceToken`, deletes earlier unpaid codes, and issues a fresh code for the same token; `POST /api/users/device-pairing/status` checks `FindByToken` when given a Bearer token; `POST /api/users/device-pairing/verify` prefers `middleware.UserID`, locks `Carepartner` first `FOR UPDATE` (matching refresh lock order to avoid deadlocks), guards `Carepartner.caregiver_id IS NULL`, and activates the exact linked `device_token_id` via `ActivateTx` (or revokes unrevoked tokens in the temporary `NULL` `device_token_id` fallback). Legacy `PUT /api/me` (`UpdateMeHandler`) has been removed; temporary `{ carepartner_id }` / `{ caregiver_id }` / `NULL` `device_token_id` fallbacks stay until the tablet app (PR 4) and route lockdown (PR 5) ship. `middleware/access.go` (`CarepartnerAuthorizer`, `CheckCarepartnerAccess`, `CheckCaregiverCarepartnerAccess`, `CheckCaregiverSelf`) is wired into carepartner/caregiver controllers via `.WithAccess(...)` in `main.go` (zero DB queries for tablet tokens; lazy `Carepartner.caregiver_id` lookup for caregiver sessions; unauthenticated requests still pass until route middleware is attached in PR 5). `CaregiverService.DeleteCaregiver` revokes unrevoked `DeviceToken` rows for the caregiver's carepartners inside its transaction before unpairing them; `CarepartnerService.DeleteCarepartner` deletes dependent `DevicePairing` and `Playback` rows in one transaction and removes the carepartner's MinIO media objects after commit.

### Data model

The schema lives in Goose migrations under `server/internal/migrations/sql/`; there is no `init/database.sql` (see `server/CLAUDE.md` for running them). The content model (ticket i332, migration 3): `Media` holds a carepartner's photos, videos and audio (kind, display name, MinIO object key, duration). `ScreenSettings` (one row per carepartner, created with the carepartner) holds the awake hours. `ScreenWidget` places a widget on the tablet's fixed 4×3 grid by its top-left and bottom-right cells (`col_start`, `row_start`, `col_end`, `row_end`, both inclusive; migration 6), so one widget can cover several cells. The server lets any type be any size, but the frontends give each type one fixed size (`WIDGET_SIZES` in `shared/widgets/widgetSizes.ts`) and the tablet skips a widget that isn't its type's size. Every screen has the day and time in the top-left 2×2 (`DAY_TIME_AREA` in `shared/widgets/gridPlacement.ts`): the tablet and the caregiver's editor both draw it there, it is never stored, and no widget may cover it, so the tablet skips one that does and the editor drops it (and removes it on the next save). Only the two frontends enforce this; the server doesn't check it. There are no layout presets. The grid size and the inside-the-grid and no-overlap rules are in Go (`services/screen_widgets/grid.go`, which must match `GRID` in `shared/widgets/grid.ts`), and `PUT /api/screen-layout` saves a carepartner's whole layout in one transaction. `/api/screen` sends each widget as `col`, `row`, `width` and `height`, converted only by `AreaFrom` in `models/screen_widgets/grid_area.go`. Each widget type's `config` JSON is validated in `services/screen_widgets/config.go`. `ScheduledItem` plays media at a set time (once, daily, weekly or monthly), with `ScheduledItemSkip` rows for single deleted days; repeats are expanded in Go (`services/scheduled_items/recurrence.go`), not stored. `GET /api/screen` assembles all of it for the tablet. `Playback` (migration 2, moved onto this model by migration 3) records each attempt to play a media item, with the scheduled item for scheduled plays. The frontend contract for these endpoints is `docs/api/screen-and-media.md`. The legacy module/configuration/exception, per-type media/widget, and prompt APIs have been removed. Migration 3 drops their tables, the configuration procedures, and `auto_start`. Keep the historical migrations and baseline validation tests so existing databases can still upgrade.

Media files themselves (photo/video/audio blobs) are stored in MinIO under bucket `media`; Postgres only holds the URI/filename/type metadata. `server/cmd/main.go` ensures the `media` bucket exists on startup.

### Static frontend serving

In production the Go binary itself serves the built caregiver SPA (`/app/frontend`, copied in by the Dockerfile from the Vite build) with a catch-all route (`r.Get("/*", ...)` → `index.html`) after all `/api/*` and `/assets/*` routes are registered — so route order in `main.go` matters; API/asset routes must be registered before the SPA catch-all. The carepartner web build is served before that catch-all at `/carepartner/` by `webapp.Carepartner` (`server/internal/webapp/`): a file in the build as is, a route as its page (`/carepartner/pair` → `pair.html`, `/carepartner/` → `index.html`), anything else `+not-found.html` with a 404, and bare `/carepartner` redirects to `/carepartner/` with its query. Its responses send `Content-Security-Policy: frame-ancestors 'self'` and `X-Frame-Options: SAMEORIGIN`, so only the caregiver app on the same origin can frame it. `webapp.CarepartnerPath` must match `CAREPARTNER_WEB_BASE_URL` in `server/Dockerfile`.

### Server startup mode

`RUN_MODE` env var switches between `dev` (plain HTTP on `PORT`, default 8080) and anything else/unset (production: `autocert`-managed HTTPS on :443 restricted to `startup-da.gccis.rit.edu`, plus an HTTP→HTTPS-capable listener on :80). Don't assume TLS/autocert is active locally — `docker-compose.dev.yml` and direct `go run` default to dev-style plain HTTP.

## Frontend architecture

### Caregiver (`caregiver/`)

Standard Vite + React Router SPA (`src/App.tsx`). `AuthContext` (`src/context/AuthContext.tsx`) holds `isAuthenticated`/`user` plus the currently-selected `activeCarePartnerId` (persisted to `localStorage`, since a caregiver can manage multiple carepartners). Every route except `/login` is wrapped in `RequireLogin` (`src/components/RequireLogin.tsx`), which asks `GET /api/me` who is signed in and sends anyone else to `/login`; this is a front-end gate only, since most API routes are not auth-gated on the server. Caregiver API calls send `credentials: "include"` so the `session` cookie is included on requests, and clear auth state / redirect to `/login` when an API call returns `401` (details in `caregiver/CLAUDE.md`). Inside it, most content routes are also wrapped in `RequireCarePartner` (`src/components/RequireCarepartner.tsx`), which gates access on an active carepartner selection existing, so a logged-in caregiver with no carepartner selected gets redirected to pairing. API base URL comes from `.env.development` (`VITE_API_URL`), matching the `API_URL`/`VITE_API_URL` build args threaded through `docker-compose*.yml` and the server Dockerfile.

### Carepartner (`carepartner/`)

Expo Router app (file-based routing under `carepartner/app/`) targeting native (Android tablet is the deployment target) and web (used for development). `app/` holds routes only; everything else lives in feature folders under `src/`. `src/api/config.ts` exports `API_URL`, read from `EXPO_PUBLIC_API_URL` and defaulting to the local dev backend. `app/pair.tsx` handles the device-pairing UI; `src/pairing/carepartnerId.ts` reads and writes the paired ID through `src/storage/storage.ts`, the cross-platform (web localStorage vs. `expo-secure-store`) storage shim, and is used throughout instead of talking to `AuthContext`-style state. An earlier Electron/Raspberry Pi kiosk build was dropped in favor of the Android tablet target — don't reintroduce Electron-specific code.

### Shared code (`shared/`)

`shared/` holds framework-free rules that the caregiver preview and the tablet must agree on. It currently has awake hours (`display/awakeHours.ts`), night hours, including `nightHoursFromAwake` for the screen's awake hours (`display/nightHours.ts`), what is playing at a given time (`playback/currentlyPlaying.ts`), time of day and date labels (`widgets/timeOfDay.ts`), the server's date and time text as wording (`widgets/dateLabels.ts`), and the always-on grid's size, `fitsGrid`, `areasOverlap`, and `cornersToArea`/`areaToCorners` for converting the screen layout API's inclusive corners to a `GridArea` and back (`widgets/grid.ts`). Use those two instead of converting by hand. `widgets/widgetSizes.ts` has each widget type's one fixed size (`WIDGET_SIZES`, `hasWidgetSize`), `widgets/gridPlacement.ts` where widgets of those sizes can be placed on the grid (and `DAY_TIME_AREA`, the day and time's fixed top-left 2×2), `preview/previewAddress.ts` the names in the address the caregiver opens the carepartner's preview at (`PREVIEW_ADDRESS`), `widgets/textLimits.ts` the longest text a message, reminder or photo caption can show whole on the tablet (`TEXT_LIMITS`), which the caregiver's editor should enforce, with `fitCaption`, which cuts a longer caption to the limit with an ellipsis, and `widgets/screenWidgets.ts` widget names. `shared/README.md` lists what each file decides.

- Plain TypeScript only: no React, React Native, Expo or DOM imports, and no dependencies. Rules take the time and data as arguments and never read the clock themselves. `npm run typecheck:shared` (using `shared/tsconfig.lib.json`, without the tests) fails on a DOM API or a React import with types. `shared/tsconfig.json` is the editor's config and also covers the tests, with Jest's types from `carepartner/node_modules`.
- Import from the barrel (`import { currentlyPlaying } from "@shared"`), never a deep path, and re-export new modules from `shared/index.ts`.
- Keep code in `shared/` only if both frontends use the same rule. Anything that depends on the React Native theme or screen size stays in the app (for example `cellRect` and the grid's padding and gap).
- The carepartner reaches it through the `@shared` path in `tsconfig.json`, `watchFolders` in `metro.config.js` and the Jest `roots` and `moduleNameMapper` in `package.json`. The caregiver uses the `@shared` alias in `vite.config.ts` and `paths` and `include` in `tsconfig.app.json`.
- Write shared code to compile under the strictest settings of both apps (`import type`, no file extensions in imports, no unused locals).
