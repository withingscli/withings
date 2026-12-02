# withings: design

An agent-first CLI and MCP server for the Withings API, in Go. Binary name: `withings`.

"Agent-first" means the primary caller is an LLM, not a human:

- **JSON by default on stdout.** Every command emits machine-parseable JSON. Humans opt in to indented output with `--pretty`.
- **Schema manifest.** `withings schema` describes every command: flags (name, type, default, enum, required), stdout shape, audience, whether it mutates, whether it is deprecated, whether it prints secrets, its MCP tool, OAuth scopes, exit codes. It is reflected off the live command tree, so it cannot go stale. `withings schema --summary` is a small index; `withings schema <service> <action>` scopes to one command.
- **Typed error envelopes.** Every failure prints `{"error":{"kind","code","reason","message","hint","status"?}}` on stdout and exits with a code mapped 1:1 to `kind`.
- **NDJSON streaming with a terminator.** `--all` streams one record per line and ends with a `{"type":"summary",...}` line.
- **Secrets out of band.** Tokens and the client secret live in the OS keyring, with an AES-256-GCM encrypted file as fallback. The managed commands print nothing sensitive, and `--dry-run` redacts. The six raw endpoints whose response is itself a credential are flagged (`returns_secrets`) and are never MCP tools.
- **Sanitized stderr.** Human progress goes to stderr, stripped of ANSI, bidi and zero-width characters.
- **MCP server built in.** `withings mcp serve` exposes the same operations as MCP tools over stdio.

The stdout rule has no exceptions an agent has to know about:

- `--help`, `-h` and `withings help [command]` print the help text on stderr and one JSON document on stdout (`{"command","short","usage","subcommands"?,"schema"}`) whose `schema` field is the `withings schema ...` call that describes the same command. `help` with an unknown command is a `usage` error.
- `--version` prints the same JSON as `withings version`.
- JSON is never HTML-escaped (`SetEscapeHTML(false)` on every encoder, the error envelope and MCP text content included): `&`, `<` and `>` are written as themselves, so a URL on stdout can be used as it is.
- A panic is reported as an `internal` envelope (exit 1), never a Go stack trace with Go's own exit code 2.
- SIGINT and SIGTERM cancel the running command instead of killing the process: a plain command prints the `network`/`canceled` envelope and exits 6, and an `--all` stream that has started ends with its summary line (`"ok":false`, the same error embedded) and exits 6 too. A second signal kills the process.
- The one command whose stdout is not JSON is cobra's generated `withings completion <shell>`, which prints a shell script by definition. It is kept for humans who want tab completion but hidden (`CompletionOptions.HiddenDefaultCmd`): it is absent from help, from the help JSON's `subcommands` and from the schema, and `withings schema completion` / `withings help completion` answer `unknown_command`. An agent never meets it. The sibling Oura CLI treats its completion command the same way (present, not in the schema).

The Withings API itself (protocol, status codes, signing, date conventions, measure types, gotchas) is documented in [API-ENDPOINTS.md](API-ENDPOINTS.md). This file covers how the tool is built on it.

## Endpoint registry contract (single source of truth)

`internal/withingsapi/data/endpoints.json` is embedded into the binary and loaded into `withingsapi.Endpoints`. It has one entry per Withings operation: the 62 RPC actions plus the browser authorize URL. Each entry is curated from the vendor OpenAPI document (`internal/withingsapi/testdata/withings-openapi.yaml`) and the developer guide:

```go
type Endpoint struct {
    ID         string   // the vendor operationId, e.g. "measure-getmeas"
    Service    string   // "measure", "sleep", "notify", ...
    Path       string   // "measure", "v2/sleep", ... (appended to the base URL)
    Action     string   // the `action` form field
    Short      string   // curated one-line description
    Auth       string   // "bearer" | "client_signature" | "none" (the authorize URL)
    Scopes     []string // OAuth scopes; ScopesMode says "all" or "any_of"
    Audience   string   // "public" | "partner"
    Mutating   bool     // changes state at Withings; never retried
    Deprecated bool     // deprecated by Withings; surfaced as "deprecated" in the schema
    ReturnsSecrets string // what credential the response carries ("" for none); such an endpoint is never an MCP tool
    Params     []Param  // name, type, format, required, enum, conflicts
    ParamOneOf [][]string    // alternative parameter groups
    Pagination Pagination    // "more+offset" or "none"
    ListKey    string        // the array in the body that --all streams
    SignatureWhen *SignatureWhen // inputs that switch a bearer endpoint to a signed call
    MaxWindowSeconds     int64   // documented max startdate..enddate span
    DefaultWindowSeconds int64   // window used when the caller gives no dates
    // plus Summary, Description, Notes, ResponseShape, ...
}

func (ep *Endpoint) BuildParams(in map[string]string, o BuildOpts) (url.Values, error)
func (c *Client) Call(ctx, ep, params) (json.RawMessage, error)   // returns Withings' body
func (c *Client) Stream(ctx, ep, params, emit) (requests int, err error) // requests includes a call that failed
func (c *Client) Preview(ep, params) Preview                       // --dry-run
```

Three surfaces are generated by walking `Endpoints`, so they cannot drift:

1. the cobra commands `withings <service> <action>` (`cmd/withings/cmd_endpoints.go`),
2. the `withings schema` manifest (`cmd/withings/cmd_schema.go`, read back off the command tree and flag annotations),
3. the MCP tools `withings_<service>_<action>` (`internal/mcpserver`), for every endpoint except those marked `returns_secrets`.

`Endpoint.BuildParams` is the one place caller input is validated and normalized, for flags and MCP arguments alike:

- unknown parameters, types, closed enums, required parameters, one-of groups and conflicts are checked client-side and reported as `usage` errors whose hint lists the valid values. Conflicts are checked before one-of groups, so `--lastupdate` next to `--startdateymd` is `conflicting_params` naming both flags, not "half of a start/end pair";
- every date parameter accepts `YYYY-MM-DD`, RFC 3339 or unix seconds and is converted to what the endpoint wants (epoch seconds or `YYYY-MM-DD`); a plain date is local midnight, or 23:59:59 for an end date;
- endpoints that need a window get a default one (7 days for getactivity, getworkouts and sleep getsummary; 24 hours for sleep get);
- the documented 24-hour maximum of sleep get and getintradayactivity is enforced, because Withings silently truncates beyond it; `--all` instead walks the window in 24-hour chunks;
- when `data_fields` is omitted, all documented fields are requested, because Withings otherwise returns almost nothing for activity, workouts and sleep;
- credential parameters (`client_id`, `nonce`, `signature`, `client_secret`) are never caller input; the client adds them.

Coverage is proven by tests, not asserted: `TestRegistryCoversVendorSpec` parses the vendor OpenAPI document and fails if any operation lacks a registry entry with the same URL, method and action (or the reverse), and `TestEveryEndpointHasACommand` fails if any registry entry lacks a CLI command or a flag for one of its parameters.

Curated commands (`withingsapi.CuratedCommands`: measures, weight, body, bp, devices, goals, whoami) follow the same pattern one level up: one definition with `Params` behind a CLI command, its schema entry and its MCP tool. They call registry endpoints and decode the result. `measures` flattens `measure getmeas` to one record per value and applies `value x 10^unit` with exact decimal arithmetic, so no caller does exponent math.

## HTTP client

- `POST <base>/<path>`, form-encoded, `User-Agent: withings-cli/<version>`. The base URL is `https://wbsapi.withings.net`, overridable with `WITHINGS_API_BASE`. The override applies to every request the tool sends: data calls and also the token exchange, refresh, `getnonce` and revoke in `cliauth`. The browser consent URL is on another host and has its own override, `WITHINGS_AUTHORIZE_URL`. The two are endpoint overrides, mainly for testing against a local fake (and for contracted US-cloud partners). Both must be `https://`; plain `http://` is accepted for localhost only, because these hosts receive the client secret and the tokens. Anything else is a `config` error (`bad_endpoint_override`, exit 4) before any command runs.
- `--timeout` is the HTTP timeout in seconds (default 30, 0 disables it). A negative value is a `usage` error (`bad_timeout`, exit 3).
- Redirects are never followed: Go would re-send the form body (signature, refresh token, client secret) to the redirect target.
- Withings answers HTTP 200 with `{"status","body","error"}`. Status 0 prints `body` as-is. Any other status becomes an error envelope carrying the status (table below).
- Bearer endpoints use `cliauth.AccessToken` (the `--token` flag and `WITHINGS_TOKEN` override it). A stored token that Withings rejects is force-refreshed once and the call repeated.
- Signed endpoints fetch a nonce through the registry's own `signature getnonce` and sign `action,client_id,nonce` with `cliauth.Signature`, the same HMAC that login and revoke use. The client id and secret come from `WITHINGS_CLIENT_ID`/`WITHINGS_CLIENT_SECRET` or the stored credentials.
- Read-only calls are retried up to three times on transport errors, HTTP 5xx and status 522. Mutating calls are never retried. Status 601 (rate limit) is not retried: the limit is per minute.
- Credentials are resolved lazily, so `--dry-run` and validation errors need none.
- `--all` stops with `pagination_stuck` when Withings reports more data with an offset it has already handed out (the same one again, or a cycle), instead of looping.
- A status 214 on an endpoint with scopes gets a hint with a complete re-login command: `withings auth login --scopes <granted scopes plus the missing one>` (the default set when nothing is stored). `--scopes` replaces the grant, so naming only the missing scope would drop the others.

## Credential store and refresh

- Tokens and the client secret are one JSON blob in the OS keyring, or in `credentials.enc` (AES-256-GCM, mode 0600, written through a temp file and rename) next to its key `credentials.key` (0600) when no keyring is available. The key is created once, atomically, and never replaced while credentials exist: an unreadable or corrupt key is reported as a `config` error, because a new key would make the stored refresh token undecryptable.
- `auth logout` deletes both `credentials.enc` and `credentials.key` (and the pending-login file); the next login creates a fresh key. Only the empty `refresh.lock` may remain in the config directory.
- Withings rotates the refresh token on every refresh. A refresh is serialized across processes by a lock on `refresh.lock` in the config directory (`flock` on Unix, `LockFileEx` on Windows, both released by the system if the holder dies), the store is re-read under the lock, and the rotated pair is saved before the new access token is used.

## Error kinds and exit codes

| code | kind | Withings status | meaning | agent action |
|------|------|-----------------|---------|--------------|
| 0 | ok | 0 | success | continue |
| 1 | internal | | bug / unexpected | surface |
| 2 | auth | 100-102, 200, 401 | missing, invalid or expired credentials | run `withings auth login`; do not loop |
| 3 | usage | the "invalid params" family (201-213, 503, ...) | bad flags, values or dates, caught client-side or by Withings | fix the invocation |
| 4 | config | | config file or keyring problem | run `withings doctor` |
| 5 | api | 2554, 524, everything else | Withings failed or refused for another reason | inspect `.error.reason` and `.error.status` |
| 6 | network | 522 | timeout, DNS, connection | retry with backoff |
| 7 | ratelimit | 601 | too many requests | wait 60 seconds, retry with backoff |
| 8 | forbidden | 214, 277, 2553, 2555 | missing scope, API plan or partner contract | do not retry |

Any rejection of a partner endpoint gets a hint that it needs a partner/enterprise plan, whichever family Withings reports it in.

## Command tree

```
withings measures | weight | body | bp        # decoded measures (--types, --start, --end, --last-update, --latest, --all)
withings devices | goals | whoami             # decoded devices and goals; local identity
withings <service> <action>                   # all 63 registry endpoints, raw; --dry-run on each, --all where it pages
                                              #   ([prints secrets] on the six that return credentials)
withings auth login|status|refresh|logout     # OAuth2, credential store
withings doctor                               # onboarding diagnostics
withings schema [command...] [--summary]      # manifest
withings mcp serve [--allow-write] [--partner]
withings version
withings help [command...]                    # help text on stderr, a JSON pointer to the schema on stdout
withings completion <shell>                   # hidden; the one non-JSON stdout (see above)
```

Global flags: `--pretty`, `--timeout`, `--config`, `--token`.

`--all` prints the ordinary error envelope if it fails before the first page arrives. Once a page has arrived, a failure is reported in the summary line (`"ok":false` plus `"error"`) and by the exit code, and no second document is written. `requests` in the summary is the number of API calls made, including the one that failed.

In the schema, every command entry carries `deprecated` and `returns_secrets` (booleans) and, when it has an MCP twin, `mcp_tool`: its own tool, so `weight` reports `withings_weight`, not the tool of the `measure getmeas` endpoint underneath it. The `endpoint` object describes the Withings endpoint the command calls.

## MCP

`withings mcp serve` uses the official Go SDK over stdio. Tools: the seven curated commands, one per endpoint that returns no secrets, `withings_auth_status` and `withings_version`. Input schemas are built from the registry (enums included) with `additionalProperties: false`, and the server enforces that: an undeclared argument is an `unknown_param` usage error on every tool. Read-only tools carry `readOnlyHint`. Every endpoint tool declares and honours `dry_run`; the curated and diagnostic tools do not.

| flags | tools |
|-------|-------|
| (none) | 25: 9 curated and diagnostic tools plus 16 public read-only endpoints |
| `--allow-write` | 29: plus 4 public mutating endpoints |
| `--partner` | 40: plus 15 partner read-only endpoints |
| both | 66: plus 22 partner mutating endpoints |

**Tokens never reach a model's context.** The six endpoints whose response contains access and refresh tokens (`oauth2 requesttoken`, `oauth2 getdemoaccess`), a client secret (`oauth2 createclient`) or an authorization code (`oauth2 recoverauthorizationcode`, `user activate`, `dropshipment createuserorder`) carry `returns_secrets` in the registry, and `mcpserver.Options.Exposed` excludes them under every flag combination. The mechanism is the registry attribute, not a name list in the server; `TestSecretReturningEndpointsAreNeverTools` checks both that marked endpoints are never tools and that no endpoint with a token, secret or code in its documented response is left unmarked. The raw CLI commands stay, tagged `[prints secrets]` with a warning in their help and `"returns_secrets": true` in the schema.

A tool returns Withings' `body` as JSON text. A failure returns the same error envelope as the CLI with `isError` set. There is no streaming over MCP: page with `offset`. Tool and argument descriptions are written for a caller without a CLI and never refer to flags (`TestDescriptionsAndResultsAreMCPNative`).

## Verification status

v0.1.0 is verified against the vendor OpenAPI document (`TestRegistryCoversVendorSpec`) and a strict in-process fake Withings that rejects requests the spec would not accept (`TestEndToEndLifecycle`). It has not yet been run against a live Withings account. Whether Withings accepts an `http://localhost` Callback URL for a given app is unconfirmed; the headless `auth login --print-url` / `--code` flow works with whatever callback URL the app has registered and is the fallback.

## Package layout

```
cmd/withings/          # package main: root, auth, doctor, schema, mcp, generated endpoint and curated commands
internal/withingsapi/  # registry (data/endpoints.json), parameter normalizer, HTTP client, curated decoders
internal/cliauth/      # OAuth2 flow, keyring and encrypted-file store, token refresh, request signature
internal/envelope/     # error envelope, kinds, exit codes
internal/output/       # JSON/NDJSON writers, stderr sanitizer
internal/mcpserver/    # MCP tools generated from the registry
```
