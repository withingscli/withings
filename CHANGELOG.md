# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-12-01

First release.

### Added

- **Decoded commands** for everyday data: `measures`, `weight`, `body` and
  `bp` flatten `measure getmeas` to one record per measure with
  `value x 10^unit` applied by exact decimal arithmetic, a type `key` and a
  `unit`; `--latest` returns the newest measure of each type. `devices` and
  `goals` decode the device list and the user's goals; `whoami` reports the
  stored identity without a network call.
- **Every Withings endpoint as a raw command**, `withings <service> <action>`:
  all 63 operations of the vendor OpenAPI document (62 RPC actions plus the
  authorization URL), generated from one embedded registry. 22 are usable by
  a self-serve developer app; 41 are partner-only and marked `[partner]`.
- **Parameter normalization**: every date flag accepts `YYYY-MM-DD`, RFC 3339
  or unix seconds and is converted to what the endpoint wants; default
  windows; `data_fields` defaults to every documented field; enums, required
  parameters, one-of groups and conflicts are checked client-side; windows
  longer than 24 hours are refused on `sleep get` and
  `measure getintradayactivity`, which Withings would silently truncate.
- **Pagination**: `--offset` for manual paging and `--all` to follow
  `more`/`offset` (or walk a window in 24-hour chunks) and stream NDJSON
  ending in one `{"type":"summary"}` line.
- **`--dry-run`** on every raw command: prints the exact request with secrets
  redacted and sends nothing. Mutating commands are marked and never retried.
- **Typed error envelope** `{"error":{kind,code,reason,message,hint,status?}}`
  on stdout with a stable exit-code enum: `internal` 1, `auth` 2, `usage` 3,
  `config` 4, `api` 5, `network` 6, `ratelimit` 7, `forbidden` 8. Withings'
  in-body status numbers are mapped to these kinds.
- **`withings schema`**: a JSON manifest of every command, flag, enum, scope
  and exit code reflected off the live command tree; `--summary` for a compact
  index and `schema <command>` for one entry.
- **OAuth2 login** against your own Withings developer app: loopback redirect
  on `http://localhost:8989/callback`, pasted redirect, a two-step
  `--print-url` / `--code` flow for headless use, `--demo` for the Withings
  demo user and `--token-stdin` for a raw token. `auth status`, `auth refresh`
  and `auth logout` (which revokes the grant at Withings).
- **Credential storage** in the OS keyring, with an AES-256-GCM encrypted file
  as fallback; access tokens are refreshed automatically and rotated refresh
  tokens persisted. `WITHINGS_TOKEN`, `WITHINGS_CLIENT_ID` and
  `WITHINGS_CLIENT_SECRET` for environments without a store.
- **Request signing** (nonce plus HMAC) for the endpoints that need the
  application's client ID and secret instead of a user token.
- **`withings doctor`**: onboarding diagnostics as JSON (config directory,
  credential backend, credentials, network, clock skew, token validity).
- **MCP server** (`withings mcp serve`) on stdio: the decoded commands, one
  tool per endpoint, `withings_auth_status` and `withings_version`. Public
  read-only tools by default; `--allow-write` adds mutating tools (each takes
  `dry_run`) and `--partner` adds partner-only ones.
- **Distribution**: Homebrew cask (`brew install withingscli/withings/withings`),
  release archives for macOS, Linux and Windows with checksums and a cosign
  signature, and `go install`.
- Documentation: README, AGENTS.md, docs/MCP.md, docs/API-COVERAGE.md,
  docs/API-ENDPOINTS.md and docs/DESIGN.md.

[Unreleased]: https://github.com/withingscli/withings/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/withingscli/withings/releases/tag/v0.1.0
