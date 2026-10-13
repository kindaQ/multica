# Repository Guidelines

This file provides guidance to AI agents when working with code in this repository.

> **Single source of truth:** This file is a concise pointer document.
> All authoritative architecture, coding rules, and conventions
> live in **CLAUDE.md** at the project root. Read that file first.
> Use `Makefile`, `package.json`, and `pnpm-workspace.yaml` as the
> source of truth for the full command list.

## Quick Reference

### Architecture

Go backend + monorepo frontend (pnpm workspaces + Turborepo) with shared packages.

- `server/` - Go backend (Chi router, sqlc, gorilla/websocket)
- `apps/web/` - Next.js frontend (App Router)
- `apps/desktop/` - Electron desktop app
- `apps/mobile/` - Expo / React Native iOS app (read `apps/mobile/CLAUDE.md` first)
- `apps/docs/` - Fumadocs documentation site
- `packages/core/` - Headless business logic (Zustand stores, React Query hooks, API client)
- `packages/ui/` - Atomic UI components (shadcn/Base UI, zero business logic)
- `packages/views/` - Shared business pages/components
- `packages/tsconfig/` - Shared TypeScript config
- `packages/eslint-config/` - Shared ESLint config

### State Management (critical)

- **React Query** owns all server state (issues, members, agents, inbox, workspace list)
- **Zustand** owns client/view state (view filters, drafts, modals, desktop tab state); current workspace identity is route-driven and only mirrored for platform plumbing
- All Zustand stores live in `packages/core/` - never in `packages/views/` or app directories
- WS events update React Query for server data; store writes are only for clearing client-owned pointers with a single responder/self-event guard

### Package Boundaries (hard rules)

- `packages/core/` - zero react-dom, zero localStorage, zero process.env
- `packages/ui/` - zero `@multica/core` imports
- `packages/views/` - zero `next/*`, zero `react-router-dom`, use `NavigationAdapter` for routing
- `apps/web/platform/` - only place for Next.js APIs

### Database Migrations (hard rules)

- Never add database foreign keys or cascading actions. Enforce relationships and perform dependent cleanup explicitly in the application layer, using transactions when the operation must be atomic.
- Every index created by a migration, including unique indexes and indexes on new tables, must use `CREATE [UNIQUE] INDEX CONCURRENTLY`. Keep each concurrent index build in its own single-statement migration file.

### Commands

```bash
make dev              # Auto-setup + start everything
pnpm typecheck        # TypeScript check
pnpm test             # TS unit tests (Vitest)
make test             # Go tests
make check            # Full verification pipeline
make selfhost-build   # Build backend/web from this checkout and run via docker compose
make selfhost-stop    # Stop the self-hosted Docker Compose stack
```

### Self-Host Deploy (Docker Compose)

`docker-compose.selfhost.yml` + `docker-compose.selfhost.build.yml` build
`multica-backend:dev` and `multica-web:dev` from this checkout. Default ports:
frontend `23000`, backend `28080`. Backend applies pending SQL migrations on
startup; the ledger is in Postgres `schema_migrations`.

```bash
git stash push -m "deploy $(date +%s)" && git pull && git stash pop
git diff HEAD@{1} HEAD --stat -- server/migrations/
docker compose -f docker-compose.selfhost.yml -f docker-compose.selfhost.build.yml build
docker compose -f docker-compose.selfhost.yml -f docker-compose.selfhost.build.yml up -d --force-recreate --no-deps backend frontend
curl -sS -o /dev/null -w "web %{http_code}\n" http://localhost:23000
docker compose -f docker-compose.selfhost.yml -f docker-compose.selfhost.build.yml exec -T backend wget -qO- http://localhost:8080/health
docker compose -f docker-compose.selfhost.yml -f docker-compose.selfhost.build.yml exec -T postgres psql -U multica -d multica -c "SELECT version, applied_at FROM schema_migrations ORDER BY version DESC LIMIT 6;"
```

See CLAUDE.md "Self-Host Deploy Workflow" for the authoritative procedure.
