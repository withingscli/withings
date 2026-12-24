# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.4.1] - 2026-12-24

### Changed

- `--shortname` and `--firstname` on `wcli user activate` and
  `wcli dropshipment createuserorder` (and the same MCP tool arguments)
  describe which name a device shows, following Withings' API document of
  2026-12-10: some scales show the shortname, other scales and the blood
  pressure monitors show the firstname. That document has no other change: no
  new, changed or removed endpoint, parameter or measure type.
- `zalando/go-keyring` v0.2.9.
- The release is built with GoReleaser v2.20.7. Every GitHub Action and
  `go install` in the build is pinned to a commit SHA, and GoReleaser and
  `mcp-publisher` are checked against a pinned SHA-256 digest before they run.

### Fixed

- The README gives the free plan's current limit: 100 active users until
  Withings reviews the app, and 10 while its callback URL is on localhost.

## [0.4.0] - 2026-12-13

### Added

- Paste-back login for hosts with no browser, such as `wcli mcp serve` on a
  NAS or in a container behind an MCP host. The MCP tools
  `withings_auth_begin` (optional `scopes`, `demo`) and
  `withings_auth_complete` (`redirect_url`) return a link to approve on any
  device and finish the login from the address the browser lands on, which
  must be passed back within 30 seconds (Withings codes expire that fast).
  The CLI has the same flow as `wcli auth begin` and
  `wcli auth complete <address>` (or `-` for stdin). The app's client ID and
  secret come only from `WITHINGS_CLIENT_ID`/`WITHINGS_CLIENT_SECRET` or an
  earlier login's stored copy, never from tool arguments or flags, and no
  result contains a secret. `WITHINGS_REDIRECT_URI` replaces the default
  `http://localhost:8989/callback`. New error reasons:
  `missing_app_credentials`, `invalid_redirect_uri`,
  `no_pending_authorization`, `authorization_expired`,
  `invalid_redirect_url`, `app_credentials_changed`; a refused code is
  `code_exchange_failed` with a hint to start over.
- With the app credentials configured, a data tool called without a usable
  login (`no_credentials`, `refresh_token_rejected`, `token_expired`) now
  returns the login link in a `login` object next to the error. Calls made
  together get the same link, and a login already in progress is never
  replaced.
- `withings_auth_status` reports `app_credentials` (`env`, `stored` or
  `null`) and, when not logged in, a `hint`.
- The MCP bundle asks for the Withings app's client ID and client secret
  (`user_config`, the secret marked sensitive) and passes them to the server
  as `WITHINGS_CLIENT_ID` and `WITHINGS_CLIENT_SECRET`.

### Changed

- A default MCP session has 37 tools (41, 52 and 78 with the flags).
  The two login tools are annotated neither read-only nor destructive.
- `wcli schema` lists `WITHINGS_REDIRECT_URI`, and marks `auth complete` as
  mutating (it changes the stored credentials).

## [0.3.3] - 2026-12-13

### Changed

- Built with Go 1.27.5, with every module dependency at its latest release,
  including `modelcontextprotocol/go-sdk` v1.9.1. The MCP server's
  `initialize` and `tools/list` output and the `wcli schema` manifest are
  unchanged.

## [0.3.2] - 2026-12-03

### Added

- An MCP bundle, `wcli_0.3.2.mcpb`, on every release: macOS (universal),
  Windows (amd64) and Linux (amd64, arm64). It runs the read-only
  `wcli mcp serve`.
- A listing in the official MCP Registry as `io.github.withingscli/wcli`,
  published by CI from each release with GitHub OIDC.

## [0.3.1] - 2026-12-02

The first release run against a live Withings account (one account, one
BodyFit scale).

### Fixed

- `wcli weighins` showed whole-body readings from a real BodyFit (fat free
  mass, muscle mass, bone mass, water, visceral fat, basal metabolic rate,
  metabolic age) as a one-entry `segments` object, because the scale tags them
  with a position. They are plain readings again and keep `position`.
- `wcli weighins --latest` returns the fuller weigh-in when two share a
  second. A BodyFit reports each step twice, once under the undocumented
  attribution 10009 without weight, and that copy could be picked as latest.
- BodyFit is named: model id 20, read from a live response, is in the model
  table, so `wcli devices` and every decoded read carry `model_name`.
- `wcli mcp serve --help` lists every decoded tool; the list is generated from
  the registry so it cannot fall behind again.

## [0.3.0] - 2026-12-02

### Added

- `wcli weighins` (MCP tool `withings_weighins`): one record per weigh-in
  instead of one per value. The measure groups a single step on the scale
  arrives as are merged (same device, second, category and attribution), the
  readings are keyed by name with value and unit, and the per-segment
  readings are nested by limb. Manual entries and ambiguous groups are never
  merged with another group. Same window flags, pagination, `--all` and
  `--latest` as `wcli body`, and the same default type set.
- Decoded measure records carry `attrib_name` (`device`, `device_ambiguous`,
  `manual`, `manual_at_creation`, `bpm_auto`, `confirmed`,
  `guided_conditions`) beside the numeric `attrib`, and a boolean
  `ambiguous` that is true when the device could not tell which user it
  measured.
- A decoded page that holds an ambiguous group carries `warnings`, listing
  the `grpid`s and naming the call that confirms or rejects one:
  `wcli measure confirmuser --grpid <grpid> --is-confirmed=true|false` on the
  command line, the `withings_measure_confirmuser` tool over MCP. With
  `--all` the warnings are in the summary line.
- `--units imperial` (MCP argument `units`) on `measures`, `weight`, `body`,
  `bp`, `weighins` and `goals`: kg to lb, m to in (with `feet_inches`), °C to
  °F, rounded half away from zero to 2 decimals. The metric
  value stays in `metric:{value, unit}` next to `raw`. Decoded pages report
  the unit system in `units`. Pulse wave velocity stays in m/s: it is a
  clinical measure and ft/s means nothing to the person reading it.
- Nine decoded commands, each also a read-only MCP tool in the default set,
  so that every personal read is readable without a lookup table:
  `wcli activity` (`measure getactivity`), `wcli intraday`
  (`measure getintradayactivity`), `wcli workouts` (`measure getworkouts`),
  `wcli nights` (`sleep getsummary`), `wcli sleep-stages` (`sleep get`),
  `wcli ecg` (`heart list`), `wcli ecg-signal` (`heart get`),
  `wcli stethoscope` (`stetho list`) and `wcli stethoscope-signal`
  (`stetho get`). They request every data field, give times as RFC 3339 in
  the record's timezone, put the unit in the field name (`soft_seconds`,
  `distance_m`, `hr_average_bpm`), add a name beside every coded value
  (`category_name`, `state_name`, `afib_name`, `afib_details_name`,
  `wearposition_name`, `position_name`, `attrib_name`, `brand_name`,
  `model_type`, `model_name`) while keeping the number, and pass unknown
  codes and fields through. `--start`/`--end` take `YYYY-MM-DD`, RFC 3339 or
  unix seconds; one page by default, `--all` for NDJSON with a summary line;
  `--units imperial` adds miles, feet, yards and °F beside the metric values.
  The raw `wcli <service> <action>` commands are unchanged.
- Epoch-keyed objects come back as lists sorted by time: the intraday
  `series` (`samples`), every per-sample series inside a sleep segment
  (`hr_bpm`, `rr_breaths_per_min`, `snoring_seconds`, ...), and
  `night_events` on a night.
- `model_name` on `wcli devices`, on decoded measure records and weigh-ins
  (which now also keep `model_id`) and on every decoded read, resolved from
  one table of the model ids Withings documents. A model Withings has not
  documented, BodyFit included, passes through unchanged.
- Measure types 158 and 159 (Nerve Health Score left foot, right foot) decode
  as `nerve_health_score_left_foot` and `nerve_health_score_right_foot`
  instead of `type_158` and `type_159`.
- `position_name` for the position codes 15 to 31 (the stethoscope and ECG
  placements), completing the vendor table.
- A record of measure type 139 (atrial fibrillation from PPG) carries a
  `note` saying its code is undocumented; Withings publishes no value table
  for it and none is guessed.
- `--latest` on the measure commands and on `weighins` also warns about an
  ambiguous group that is in the window but older than the records returned;
  the message says such groups are "not among the records returned".
- A test driven by `internal/withingsapi/data/devices.json` that fails
  unless every reading of every documented device (27 devices, 331 readings)
  is reachable through a decoded command and comes back named.
- The MCP server exposes 35, 39, 50 or 76 tools depending on its flags (ten
  more than in 0.2.1 in each case: `withings_weighins` and the nine tools
  above).
- Regression tests proving a reading at a position code without a known name
  survives the flat records, `--latest` and a merged weigh-in
  (`position_<code>`).

## [0.2.1] - 2026-12-02

### Added

- Decoded measure records carry `position_name` beside the numeric
  `position` (`right_arm`, `left_arm`, `left_leg`, `right_leg`, `torso`, ...),
  so segmental body composition reads limb by limb without a lookup table.

### Changed

- `wcli body` (and the `withings_body` MCP tool) now requests all 16 readings
  Withings lists for the BodyFit scale: standing heart rate, the three
  segment types, vascular age and pulse wave velocity join the set.

## [0.2.0] - 2026-12-02

### Changed (breaking)

- **The command is now `wcli`, not `withings`.** `wcli` stands for Withings
  CLI and is shorter to type. Every command keeps its arguments, flags and
  output: `withings weight --latest` is now `wcli weight --latest`. There is
  no `withings` alias; scripts and MCP client configs that run `withings`
  must run `wcli` instead.
- The Homebrew cask `withings` is replaced by the cask `wcli` in the same
  tap: `brew uninstall withings`, then
  `brew install withingscli/withings/wcli`. The Go install path is
  `go install github.com/withingscli/withings/cmd/wcli@latest`, and release
  archives are named `wcli_<version>_<os>_<arch>`.
- The schema manifest and the welcome JSON report `"tool": "wcli"`, and
  every hint names `wcli` (for example `run 'wcli auth login'`).
- Unaffected: stored credentials, the config directory (still named
  `withings`), the keyring entry, every `WITHINGS_*` environment variable,
  the MCP tool names (`withings_weight`, `withings_measure_getmeas`, ...),
  the MCP server name `withings`, the `withings-cli` User-Agent, the Go
  module path and the repository. Nobody has to log in again.

### Fixed

- `auth logout` no longer leaves an empty `refresh.lock` behind: the config
  directory is empty after a logout.
- `oauth2 authorize2` needs only the client id (`WITHINGS_CLIENT_ID` or the
  one a login stored). It used to fail with `no_client_credentials` unless a
  client secret was configured too, although the URL carries no secret.
  Without a client id the error is now `auth`/`no_client_id`.

### Changed

- The source carries no comments. `TestRepositoryHasNoComments`
  (`internal/repolint`) fails `go test ./...` for any comment in Go, shell,
  YAML, JSON or the `Makefile` that a tool does not parse. The rationale the
  comments held moved to `docs/DESIGN.md` ("Rationale") and the new
  `docs/RELEASING.md`.
- `make cover` runs the race test suite with a coverage profile and fails
  under the floor in the `Makefile` (92.5%; the suite is at 93.5%). It is
  part of `make check` and runs in CI on Linux.
- Test coverage rose from 80.1% to 93.5% of statements, mostly in the
  credential store, the refresh lock, the OAuth error paths, `auth` and
  `doctor`.

## [0.1.0] - 2026-12-01

First release.

### Status

Verified against the vendor OpenAPI document and a strict in-process fake of
the Withings API, not yet against a live Withings account. Whether Withings
accepts an `http://localhost` Callback URL for a given app is unconfirmed;
the headless `auth login --print-url` / `--code` flow is the fallback.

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
  The six whose response is itself a credential (tokens, a client secret or
  an authorization code) are marked `[prints secrets]` with a warning in
  their help.
- **Parameter normalization**: every date flag accepts `YYYY-MM-DD`, RFC 3339
  or unix seconds and is converted to what the endpoint wants; default
  windows; `data_fields` defaults to every documented field; enums, required
  parameters, one-of groups and conflicts are checked client-side (mutually
  exclusive flags are reported as such, naming both); windows
  longer than 24 hours are refused on `sleep get` and
  `measure getintradayactivity`, which Withings would silently truncate.
- **Pagination**: `--offset` for manual paging and `--all` to follow
  `more`/`offset` (or walk a window in 24-hour chunks) and stream NDJSON
  ending in one `{"type":"summary"}` line, also when a later page fails or
  the command is interrupted; `requests` counts every call made, the failed
  one included.
- **`--dry-run`** on every raw command: prints the exact request with secrets
  redacted and sends nothing. Mutating commands are marked and never retried.
- **Typed error envelope** `{"error":{kind,code,reason,message,hint,status?}}`
  on stdout with a stable exit-code enum: `internal` 1, `auth` 2, `usage` 3,
  `config` 4, `api` 5, `network` 6, `ratelimit` 7, `forbidden` 8. Withings'
  in-body status numbers are mapped to these kinds. A missing-scope error
  (status 214) hints a complete `auth login --scopes` command: the scopes
  already granted plus the missing one.
- **A stdout contract without exceptions**: `--help`, `-h` and `help` print
  their text on stderr and a JSON pointer to the schema on stdout; `--version`
  prints the version JSON; a panic is an `internal` envelope; Ctrl-C and
  SIGTERM cancel the command, which exits 6 (`network`/`canceled`); a negative
  `--timeout` is a usage error. JSON is never HTML-escaped. The shell
  `completion` command is hidden, being the one output that is not JSON.
- **`withings schema`**: a JSON manifest of every command, flag, enum, scope
  and exit code reflected off the live command tree; `--summary` for a compact
  index and `schema <command>` for one entry. Each entry carries `deprecated`,
  `returns_secrets` and the command's own `mcp_tool`.
- **OAuth2 login** against your own Withings developer app: loopback redirect
  on `http://localhost:8989/callback`, pasted redirect, a two-step
  `--print-url` / `--code` flow for headless use, `--demo` for the Withings
  demo user and `--token-stdin` for a raw token. `auth status`, `auth refresh`
  and `auth logout` (which revokes the grant at Withings and removes the
  stored credentials, including the encrypted file's key).
- **Credential storage** in the OS keyring, with an AES-256-GCM encrypted file
  as fallback; access tokens are refreshed automatically and rotated refresh
  tokens persisted. `WITHINGS_TOKEN`, `WITHINGS_CLIENT_ID` and
  `WITHINGS_CLIENT_SECRET` for environments without a store.
- **Endpoint overrides** for testing: `WITHINGS_API_BASE` and
  `WITHINGS_AUTHORIZE_URL`. They must be https (http is accepted for
  localhost only); anything else is a `config` error, exit 4.
- **Request signing** (nonce plus HMAC) for the endpoints that need the
  application's client ID and secret instead of a user token.
- **`withings doctor`**: onboarding diagnostics as JSON (config directory,
  credential backend, credentials, network, clock skew, token validity).
- **MCP server** (`withings mcp serve`) on stdio: the decoded commands, one
  tool per endpoint, `withings_auth_status` and `withings_version`. Public
  read-only tools by default (25); `--allow-write` adds mutating tools (29)
  and `--partner` adds partner-only ones (40; 66 with both). Every endpoint
  tool takes `dry_run`, and undeclared arguments are rejected.
- **Tokens never reach a model's context**: the six endpoints whose response
  contains tokens, a client secret or an authorization code
  (`oauth2 requesttoken`, `oauth2 getdemoaccess`, `oauth2 createclient`,
  `oauth2 recoverauthorizationcode`, `user activate`,
  `dropshipment createuserorder`) are not MCP tools under any flag
  combination. This is a `returns_secrets` attribute in the endpoint
  registry, enforced by a test.
- **Distribution**: Homebrew cask (`brew install withingscli/withings/withings`),
  release archives for macOS, Linux and Windows with checksums and a cosign
  signature, and `go install`.
- Documentation: README, AGENTS.md, docs/MCP.md, docs/API-COVERAGE.md,
  docs/API-ENDPOINTS.md and docs/DESIGN.md. Built with Go 1.27.4.

[Unreleased]: https://github.com/withingscli/withings/compare/v0.4.0...HEAD
[0.4.0]: https://github.com/withingscli/withings/compare/v0.3.3...v0.4.0
[0.3.3]: https://github.com/withingscli/withings/compare/v0.3.2...v0.3.3
[0.3.2]: https://github.com/withingscli/withings/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/withingscli/withings/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/withingscli/withings/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/withingscli/withings/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/withingscli/withings/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/withingscli/withings/releases/tag/v0.1.0
