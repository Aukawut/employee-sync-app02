# Employee Sync APP02 — Design (short)

## Intent
Sync employee data daily from DB_USER_MIRROR.dbo.TB_USER_EMPLOYEE (SQL 2022, 10.144.1.101)
to DB_ITDATA.dbo.tbl_HRS_Users (SQL 2005, 10.144.1.87). Cross-version linked server / stored
procedure is not possible, so a Go service does it. Deploy on Ubuntu 22.04 with Docker Compose.

## Goals
- Upsert by UHR_EmpCode, every day at 07:00 Asia/Bangkok, plus manual trigger via API.
- HTML report email after every run (success or failure) to MAIL_DEV_RECIPIENT.

## Non-goals / anti-goals
- Target rows missing from source: left untouched (option A — user did not pick, default).
- Never wipe/damage target if source read fails or returns 0 rows -> abort + alert mail.
- Never log or email UHR_Password / UHR_TokenKey values.

## Constraints
- SQL 2005: no MERGE, no TVP -> per-row UPDATE then INSERT if @@ROWCOUNT = 0, batched in transactions.
- SQL 2005 TLS 1.0 -> encrypt=disable on target connection.
- Column intersection only (source AD_* columns ignored; target UHR_ResignStaff untouched).

## Approaches
1. **Go container with internal scheduler + HTTP API (chosen)** — self-contained, one compose file.
2. Host crontab calling `docker compose run` — splits config between host and container.
3. Host cron + curl to API — works but needs both pieces.

## Design
- Endpoints: `GET /api/health`, `POST /api/sync` (header `X-API-Key`), `GET /api/sync/last`.
- Run lock prevents overlapping runs.
- Batches of 500 rows per transaction; row failure -> rollback batch, retry rows individually, record failures.
- Report: duration, source count, inserted, updated, unchanged-n/a, failed + EmpCode/error list.
- Config via .env (existing keys + API_KEY, SYNC_CRON, TZ, HTTP_PORT, BATCH_SIZE).

## Left to builder
Library choice (go-mssqldb, robfig/cron, net/http stdlib, net/smtp), package layout.
