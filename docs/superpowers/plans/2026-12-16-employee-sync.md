# Employee Sync APP02 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go service that upserts TB_USER_EMPLOYEE (SQL 2022) into tbl_HRS_Users (SQL 2005) daily 07:00 and on demand, mailing an HTML report.

**Architecture:** One binary: HTTP API (stdlib) + robfig/cron scheduler + Syncer. Syncer reads both tables fully, diffs in Go by UHR_EmpCode, then writes only changed rows (UPDATE / INSERT per row — SQL 2005 has no MERGE/TVP). Report mailed via plain SMTP relay.

**Tech Stack:** Go 1.24, github.com/microsoft/go-mssqldb, github.com/robfig/cron/v3, net/http, net/smtp, Docker multi-stage (alpine), docker compose.

**Spec:** docs/superpowers/specs/2026-12-16-employee-sync-design.md

## Global Constraints
- Key column `UHR_EmpCode` (trimmed). Target rows absent from source are never touched.
- Synced columns = source ∩ target (case-insensitive), minus target identity/computed columns, minus key for SET.
- Target connection `encrypt=disable` (SQL 2005 TLS 1.0).
- Source returns 0 rows -> abort, no writes, failure mail.
- Values of `UHR_Password`, `UHR_TokenKey` never appear in logs, API output, or mail (column names may).
- Schedule default `0 7 * * *`, TZ `Asia/Bangkok`.
- `POST /api/sync` requires `X-API-Key` == API_KEY; overlapping run -> 409.

## Review Focus
1. datetime2 vs datetime precision -> must not report every row "changed" daily (compare at second precision). Test in diff_test.
2. CHAR padding / trailing spaces and NULL vs "" -> NULL ≠ "", trailing spaces ignored. Test in diff_test.
3. Duplicate or blank EmpCode in source -> skipped & listed in report, not written twice. Test in syncer_test.
4. One bad row (truncation, date out of range) -> other rows still written; failure listed with EmpCode. Test in syncer_test.
5. SMTP relay unreachable -> sync result still stored/returned, mail error logged. Test in api/syncer flow (mail error doesn't fail run).

---

### Task 1: Config
Files: internal/config/config.go, config_test.go
Produces: `config.Load() (Config, error)`; Config{SrcDSN, DstDSN string; SrcTable, DstTable string; KeyColumn string; Cron, TZ, HTTPAddr, APIKey string; Mail MailConfig; SensitiveColumns []string}. Missing DB_* or API_KEY -> error naming the var.
- [ ] test Load with env set / missing; DSN for target contains `encrypt=disable`.

### Task 2: Columns + diff
Files: internal/syncer/columns.go, diff.go (+tests)
Produces: `ResolveColumns(src, dst []db.Column, key string) (cols []string, skipped []string, err error)`; `normalize(v any) any`; `diffRow(cols []string, a, b []any) []string` (changed column names).
- [ ] tests: intersection, identity excluded, key missing -> error; time precision, trailing space, NULL vs "", decimal "1.50"=="1.5", int64 vs int32.

### Task 3: Syncer
Files: internal/syncer/syncer.go, report.go (+tests with fake Store)
Consumes: Store interface {Columns, FetchAll, Insert, Update}.
Produces: `(*Syncer).Run(ctx, dryRun bool) *Report`; Report{Start, End, SourceCount, TargetCount, Inserted, Updated, Unchanged int, Failed []RowError, Skipped []RowError, Columns, IgnoredColumns []string, Changes []Change, Err string, DryRun bool}.
- [ ] tests: insert/update/unchanged classification; dup/blank keys; failure isolation; 0 source rows aborts with no writes; dry run writes nothing.

### Task 4: db.Store (mssql)
Files: internal/db/mssql.go. No unit test (needs SQL Server); verified via `-once -dry-run` against real DB.

### Task 5: Mailer + HTML report
Files: internal/mailer/mailer.go, template (+tests): subject Q/B-encoded, no sensitive values in body, plain SMTP no STARTTLS unless MAIL_STARTTLS=true.

### Task 6: API + main + cron
Files: internal/api/server.go (+test), cmd/server/main.go. Endpoints health, POST /api/sync[?dry_run=true], GET /api/sync/last. Flags `-once`, `-dry-run`.
- [ ] tests: 401 without key, 409 while running, 200 returns report JSON.

### Task 7: Docker + docs
Dockerfile, docker-compose.yml, .dockerignore, .env.example additions, readme deploy section. Verify `docker compose build`.
