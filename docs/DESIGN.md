# withings: design

An agent-first CLI and MCP server for the Withings API, in Go. Binary name: `wcli`.

"Agent-first" means the primary caller is an LLM, not a human:

- **JSON by default on stdout.** Every command emits machine-parseable JSON. Humans opt in to indented output with `--pretty`.
- **Schema manifest.** `wcli schema` describes every command: flags (name, type, default, enum, required), stdout shape, audience, whether it mutates, whether it is deprecated, whether it prints secrets, its MCP tool, OAuth scopes, exit codes. It is reflected off the live command tree, so it cannot go stale. `wcli schema --summary` is a small index; `wcli schema <service> <action>` scopes to one command.
- **Typed error envelopes.** Every failure prints `{"error":{"kind","code","reason","message","hint","status"?}}` on stdout and exits with a code mapped 1:1 to `kind`.
- **NDJSON streaming with a terminator.** `--all` streams one record per line and ends with a `{"type":"summary",...}` line.
- **Secrets out of band.** Tokens and the client secret live in the OS keyring, with an AES-256-GCM encrypted file as fallback. The managed commands print nothing sensitive, and `--dry-run` redacts. The six raw endpoints whose response is itself a credential are flagged (`returns_secrets`) and are never MCP tools.
- **Sanitized stderr.** Human progress goes to stderr, stripped of ANSI, bidi and zero-width characters.
- **MCP server built in.** `wcli mcp serve` exposes the same operations as MCP tools over stdio.

The stdout rule has no exceptions an agent has to know about:

- `--help`, `-h` and `wcli help [command]` print the help text on stderr and one JSON document on stdout (`{"command","short","usage","subcommands"?,"schema"}`) whose `schema` field is the `wcli schema ...` call that describes the same command. `help` with an unknown command is a `usage` error.
- `--version` prints the same JSON as `wcli version`.
- JSON is never HTML-escaped (`SetEscapeHTML(false)` on every encoder, the error envelope and MCP text content included): `&`, `<` and `>` are written as themselves, so a URL on stdout can be used as it is.
- A panic is reported as an `internal` envelope (exit 1), never a Go stack trace with Go's own exit code 2.
- SIGINT and SIGTERM cancel the running command instead of killing the process: a plain command prints the `network`/`canceled` envelope and exits 6, and an `--all` stream that has started ends with its summary line (`"ok":false`, the same error embedded) and exits 6 too. A second signal kills the process.
- The one command whose stdout is not JSON is cobra's generated `wcli completion <shell>`, which prints a shell script by definition. It is kept for humans who want tab completion but hidden (`CompletionOptions.HiddenDefaultCmd`): it is absent from help, from the help JSON's `subcommands` and from the schema, and `wcli schema completion` / `wcli help completion` answer `unknown_command`. An agent never meets it. The sibling Oura CLI treats its completion command the same way (present, not in the schema).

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

1. the cobra commands `wcli <service> <action>` (`cmd/wcli/cmd_endpoints.go`),
2. the `wcli schema` manifest (`cmd/wcli/cmd_schema.go`, read back off the command tree and flag annotations),
3. the MCP tools `withings_<service>_<action>` (`internal/mcpserver`), for every endpoint except those marked `returns_secrets`.

`Endpoint.BuildParams` is the one place caller input is validated and normalized, for flags and MCP arguments alike:

- unknown parameters, types, closed enums, required parameters, one-of groups and conflicts are checked client-side and reported as `usage` errors whose hint lists the valid values. Conflicts are checked before one-of groups, so `--lastupdate` next to `--startdateymd` is `conflicting_params` naming both flags, not "half of a start/end pair";
- every date parameter accepts `YYYY-MM-DD`, RFC 3339 or unix seconds and is converted to what the endpoint wants (epoch seconds or `YYYY-MM-DD`); a plain date is local midnight, or 23:59:59 for an end date;
- endpoints that need a window get a default one (7 days for getactivity, getworkouts and sleep getsummary; 24 hours for sleep get);
- the documented 24-hour maximum of sleep get and getintradayactivity is enforced, because Withings silently truncates beyond it; `--all` instead walks the window in 24-hour chunks;
- when `data_fields` is omitted, all documented fields are requested, because Withings otherwise returns almost nothing for activity, workouts and sleep;
- credential parameters (`client_id`, `nonce`, `signature`, `client_secret`) are never caller input; the client adds them.

Coverage is proven by tests, not asserted: `TestRegistryCoversVendorSpec` parses the vendor OpenAPI document and fails if any operation lacks a registry entry with the same URL, method and action (or the reverse), and `TestEveryEndpointHasACommand` fails if any registry entry lacks a CLI command or a flag for one of its parameters.

Curated commands (`withingsapi.CuratedCommands`: measures, weight, body, bp, weighins, devices, goals, whoami, and the decoded reads activity, intraday, workouts, nights, sleep-stages, ecg, ecg-signal, stethoscope, stethoscope-signal) follow the same pattern one level up: one definition with `Params` behind a CLI command, its schema entry and its MCP tool. They call registry endpoints and decode the result. `measures` flattens `measure getmeas` to one record per value and applies `value x 10^unit` with exact decimal arithmetic, so no caller does exponent math.

## HTTP client

- `POST <base>/<path>`, form-encoded, `User-Agent: withings-cli/<version>`. The base URL is `https://wbsapi.withings.net`, overridable with `WITHINGS_API_BASE`. The override applies to every request the tool sends: data calls and also the token exchange, refresh, `getnonce` and revoke in `cliauth`. The browser consent URL is on another host and has its own override, `WITHINGS_AUTHORIZE_URL`. The two are endpoint overrides, mainly for testing against a local fake (and for contracted US-cloud partners). Both must be `https://`; plain `http://` is accepted for localhost only, because these hosts receive the client secret and the tokens. Anything else is a `config` error (`bad_endpoint_override`, exit 4) before any command runs.
- `--timeout` is the HTTP timeout in seconds (default 30, 0 disables it). A negative value is a `usage` error (`bad_timeout`, exit 3).
- Redirects are never followed: Go would re-send the form body (signature, refresh token, client secret) to the redirect target.
- Withings answers HTTP 200 with `{"status","body","error"}`. Status 0 prints `body` as-is. Any other status becomes an error envelope carrying the status (table below).
- Bearer endpoints use `cliauth.AccessToken` (the `--token` flag and `WITHINGS_TOKEN` override it). A stored token that Withings rejects is force-refreshed once and the call repeated.
- Signed endpoints fetch a nonce through the registry's own `signature getnonce` and sign `action,client_id,nonce` with `cliauth.Signature`, the same HMAC that login and revoke use. The client id and secret come from `WITHINGS_CLIENT_ID`/`WITHINGS_CLIENT_SECRET` or the stored credentials.
- `oauth2 authorize2` only builds a URL, so it needs the client id alone (`WITHINGS_CLIENT_ID`, or the one a login stored) and never asks for the client secret; without one it fails with `auth`/`no_client_id`.
- Read-only calls are retried up to three times on transport errors, HTTP 5xx and status 522. Mutating calls are never retried. Status 601 (rate limit) is not retried: the limit is per minute.
- Credentials are resolved lazily, so `--dry-run` and validation errors need none.
- `--all` stops with `pagination_stuck` when Withings reports more data with an offset it has already handed out (the same one again, or a cycle), instead of looping.
- A status 214 on an endpoint with scopes gets a hint with a complete re-login command: `wcli auth login --scopes <granted scopes plus the missing one>` (the default set when nothing is stored). `--scopes` replaces the grant, so naming only the missing scope would drop the others.

## Credential store and refresh

- Tokens and the client secret are one JSON blob in the OS keyring, or in `credentials.enc` (AES-256-GCM, mode 0600, written through a temp file and rename) next to its key `credentials.key` (0600) when no keyring is available. The key is created once, atomically, and never replaced while credentials exist: an unreadable or corrupt key is reported as a `config` error, because a new key would make the stored refresh token undecryptable.
- `auth logout` deletes `credentials.enc`, `credentials.key`, the pending-login file and `refresh.lock`, so it leaves the config directory empty; the next login creates a fresh key.
- Withings rotates the refresh token on every refresh. A refresh is serialized across processes by a lock on `refresh.lock` in the config directory (`flock` on Unix, `LockFileEx` on Windows, both released by the system if the holder dies), the store is re-read under the lock, and the rotated pair is saved before the new access token is used.

## Error kinds and exit codes

| code | kind | Withings status | meaning | agent action |
|------|------|-----------------|---------|--------------|
| 0 | ok | 0 | success | continue |
| 1 | internal | | bug / unexpected | surface |
| 2 | auth | 100-102, 200, 401 | missing, invalid or expired credentials | run `wcli auth login`; do not loop |
| 3 | usage | the "invalid params" family (201-213, 503, ...) | bad flags, values or dates, caught client-side or by Withings | fix the invocation |
| 4 | config | | config file or keyring problem | run `wcli doctor` |
| 5 | api | 2554, 524, everything else | Withings failed or refused for another reason | inspect `.error.reason` and `.error.status` |
| 6 | network | 522 | timeout, DNS, connection | retry with backoff |
| 7 | ratelimit | 601 | too many requests | wait 60 seconds, retry with backoff |
| 8 | forbidden | 214, 277, 2553, 2555 | missing scope, API plan or partner contract | do not retry |

Any rejection of a partner endpoint gets a hint that it needs a partner/enterprise plan, whichever family Withings reports it in.

## Command tree

```
wcli measures | weight | body | bp        # decoded measures (--types, --start, --end, --last-update, --latest, --units, --all)
wcli weighins                             # the same data as one record per weigh-in
wcli activity | intraday | workouts       # decoded daily activity, intraday samples, workouts
wcli nights | sleep-stages                # decoded sleep summaries and sleep detail
wcli ecg | ecg-signal                     # decoded ECG recordings and one waveform
wcli stethoscope | stethoscope-signal     # decoded stethoscope recordings and one signal
wcli devices | goals | whoami             # decoded devices and goals; local identity
wcli <service> <action>                   # all 63 registry endpoints, raw; --dry-run on each, --all where it pages
                                              #   ([prints secrets] on the six that return credentials)
wcli auth login|status|refresh|logout     # OAuth2, credential store
wcli auth begin|complete                  # paste-back OAuth2 for hosts without a browser
wcli doctor                               # onboarding diagnostics
wcli schema [command...] [--summary]      # manifest
wcli mcp serve [--allow-write] [--partner]
wcli version
wcli help [command...]                    # help text on stderr, a JSON pointer to the schema on stdout
wcli completion <shell>                   # hidden; the one non-JSON stdout (see above)
```

Global flags: `--pretty`, `--timeout`, `--config`, `--token`.

`--all` prints the ordinary error envelope if it fails before the first page arrives. Once a page has arrived, a failure is reported in the summary line (`"ok":false` plus `"error"`) and by the exit code, and no second document is written. `requests` in the summary is the number of API calls made, including the one that failed.

In the schema, every command entry carries `deprecated` and `returns_secrets` (booleans) and, when it has an MCP twin, `mcp_tool`: its own tool, so `weight` reports `withings_weight`, not the tool of the `measure getmeas` endpoint underneath it. The `endpoint` object describes the Withings endpoint the command calls.

## MCP

`wcli mcp serve` uses the official Go SDK over stdio. Tools: the seventeen curated commands, one per endpoint that returns no secrets, `withings_auth_status`, `withings_auth_begin`, `withings_auth_complete` and `withings_version`. Input schemas are built from the registry (enums included) with `additionalProperties: false`, and the server enforces that: an undeclared argument is an `unknown_param` usage error on every tool. Read-only tools carry `readOnlyHint`; the two login tools carry neither `readOnlyHint` nor `destructiveHint`, because they change only the server's pending login and stored credentials. Every endpoint tool declares and honours `dry_run`; the curated and diagnostic tools do not.

| flags | tools |
|-------|-------|
| (none) | 37: 21 curated, auth and diagnostic tools plus 16 public read-only endpoints |
| `--allow-write` | 41: plus 4 public mutating endpoints |
| `--partner` | 52: plus 15 partner read-only endpoints |
| both | 78: plus 22 partner mutating endpoints |

**Tokens never reach a model's context.** The six endpoints whose response contains access and refresh tokens (`oauth2 requesttoken`, `oauth2 getdemoaccess`), a client secret (`oauth2 createclient`) or an authorization code (`oauth2 recoverauthorizationcode`, `user activate`, `dropshipment createuserorder`) carry `returns_secrets` in the registry, and `mcpserver.Options.Exposed` excludes them under every flag combination. The mechanism is the registry attribute, not a name list in the server; `TestSecretReturningEndpointsAreNeverTools` checks both that marked endpoints are never tools and that no endpoint with a token, secret or code in its documented response is left unmarked. The raw CLI commands stay, tagged `[prints secrets]` with a warning in their help and `"returns_secrets": true` in the schema.

A tool returns Withings' `body` as JSON text. A failure returns the same error envelope as the CLI with `isError` set. There is no streaming over MCP: page with `offset`. Tool and argument descriptions are written for a caller without a CLI and never refer to flags (`TestDescriptionsAndResultsAreMCPNative`).

## Rationale: why the code is the way it is

The source carries no comments (see [CLAUDE.md](../CLAUDE.md), rule 2), so the reasons behind non-obvious code live here. Each paragraph names the file it explains.

### OAuth2 flow (`internal/cliauth/oauth.go`)

The facts below come from developer.withings.com (integration guide and API reference; details in [API-ENDPOINTS.md](API-ENDPOINTS.md) section 3) and shape the whole package:

- **Authorize.** The browser opens `https://account.withings.com/oauth2_user/authorize2` with `response_type=code`, `client_id`, `state`, `redirect_uri` and a **comma-separated** `scope`. `mode=demo` logs the browser in as Withings' demo user. When a scope string comes back from Withings it is split on commas, and on spaces too, which is what the OAuth specification would use.
- **Token.** `POST <base>/v2/oauth2`, form-encoded, `action=requesttoken`. Withings documents a client-secret variant and a signature variant; the tool uses the client-secret one because it needs no nonce round trip. There is no PKCE or public-client variant, so the client secret is needed for every exchange and every refresh, which is why it is stored next to the tokens.
- **Wrapper.** Every answer is `{"status":N,"body":{...}}` and failures arrive as HTTP 200 with a non-zero status, so the HTTP status alone proves nothing. An answer without a `status` field is an error.
- **Lifetimes.** The authorization code lives 30 seconds, so it is exchanged the moment it arrives, inside the callback handling. An access token lives 3 hours; when `expires_in` is missing or unparseable that documented lifetime is assumed. A refresh token lives a year. Every refresh returns a new refresh token, and the old one dies 8 hours later or as soon as the new access token is first used. That is the reason the rotated pair is saved before the new access token is handed to anyone: using the new access token without having persisted the new refresh token would strand the account.
- **Loose typing.** `userid` and `expires_in` are documented as integers but have been seen as strings; both spellings are accepted.
- **Revoke.** `action=revoke` takes `client_id`, `userid`, a nonce and an HMAC signature, not a token. It invalidates every access and refresh token the application holds for that user and removes the application's notification subscriptions for them. A raw token stored with `--token-stdin` has neither client credentials nor user id and cannot be revoked (`not_revocable`).

The default redirect URI is `http://localhost:8989/callback`, and it must be registered verbatim as the application's Callback URL. Withings' rules for a production callback (https, a real domain, port 80 or 443) exclude it, so registering it puts the application in restricted mode, capped at 10 linked users. That is the intended setting for a personal or development application.

The default scopes are `user.info`, `user.metrics` and `user.activity`: everything the data endpoints need. `user.sleepevents` only gates sleep-event webhooks, so it is opt-in.

The token, signature and revoke requests use their own HTTP client with a fixed 20-second timeout, so `--timeout` cannot starve a refresh. Secrets travel only in the form body, never in the URL, so a transport error (which quotes the URL) cannot echo one. Redirects are refused on this client as on the data client.

A failure is *transient* when it says nothing about the credentials: HTTP 5xx, Withings status 522 (timeout) or a rate limit (status 601 or HTTP 429). Transient failures are reported as worth retrying, never as "log in again". Any definitive rejection of a refresh, on the other hand, means the grant is unusable: the refresh token expired, was revoked, was superseded by a rotation that was never saved, or the client secret was regenerated. The error kind is always chosen by what the caller can do next: `auth` needs a new login, `network`, `ratelimit` and `api` are worth a retry, `config` points at `wcli doctor`. An interrupt is reported as `network`/`canceled`, the same as for data calls, because Ctrl-C is not a bug to report.

### Redirect handling and login (`internal/cliauth/oauth.go`, `cmd/wcli/cmd_auth.go`)

- The `state` is compared (in constant time) **before anything else**, including an `error` parameter (RFC 6749 section 10.12). A local process that cannot forge the state must not be able to steer the flow, for instance by racing in `/callback?error=access_denied`. On the loopback listener a state mismatch is answered with an error page and the login keeps waiting, so an unauthenticated local request cannot abort a genuine login either.
- A bare pasted code carries no state to check; the person pasting it is the one who just authorized.
- The listener binds `127.0.0.1` (mandatory) and `::1` (best effort), because browsers resolve `localhost` to either family. It answers only the exact callback path: a callback path of `/` would otherwise match every request. A duplicate hit, such as a reload, is answered but ignored.
- Pasting the redirected URL is the only way to finish when the redirect URI is not a loopback URL (Withings' production rules demand a public https callback), and a fallback when it is but the browser runs on another machine and cannot reach the listener. With a loopback redirect, stdin is only read when a human is at a terminal, and an empty or closed stdin leaves the listener waiting.
- Prompts read stdin one byte at a time. Stdin is read more than once (client id, then the pasted redirect), and a buffered reader would swallow the later input.
- Client credentials are taken from the flag, then the environment (the path that keeps the secret off the command line and serves automation), then a previous login's stored pair, then a prompt. The secret is never echoed and never written to stdout.
- `auth login --print-url` and the later `--code` run are two processes. The first writes `login-pending.json` in the config directory: state, client id, redirect URI, scopes and the demo flag, no secret. The second verifies the state against it and reuses the exact redirect URI and scopes, because Withings rejects an exchange whose redirect URI differs. The file is trusted for one hour.
- The browser is launched by invoking the platform opener directly, never through a shell, so the URL is not interpreted.

### Paste-back login (`internal/cliauth/headless.go`, `internal/authflow`, `withings_auth_begin`/`withings_auth_complete`)

- It exists for a server with no browser and no loopback the user's browser can reach: `wcli mcp serve` on a NAS or in a container behind an MCP host, where the person is on another device. Begin and complete may run in different processes, so they share the `login-pending.json` record of `--print-url` (state, client id, redirect URI, scopes, demo flag, no secret; trusted for one hour).
- The app credentials come only from `WITHINGS_CLIENT_ID`/`WITHINGS_CLIENT_SECRET` or the store, never from a tool argument or flag, so the secret never passes through a model's context. If only one of the two variables is set the pair is reported missing, instead of being mixed with a different stored app. A value of the form `${...}` counts as unset: it is a bundle `user_config` placeholder the host did not substitute.
- Complete refuses a bare code (unlike `--code`): an agent relays the address, and only a URL carries the state to check. The state is checked before an `error` parameter, as on the loopback.
- A mismatched or malformed paste, a refused code and a failed save keep the pending record, so the user can paste the right address or re-open the same link; success, denial, expiry and a changed client id clear it. A refused code is reported as `code_exchange_failed` with "start over": the code lives 30 seconds, so the realistic cause is a slow paste.
- A data tool called without a usable login hands out the link in its error (`login`). Agents call tools in parallel, and a begin replaces the pending record, which would leave only the last link working; so this path reuses any live pending login for the same app and redirect URI, whatever its scopes, and begins one only when none is live. Begins in one process are serialized for the same reason. An explicit begin always starts afresh.
- There is no preflight of the authorize URL: Withings' consent page is the only place an unregistered Callback URL shows up.

### Request signature (`internal/cliauth/oauth.go`, `signing.go`)

The signature is hex HMAC-SHA256, keyed by the client secret, over the comma-joined **values** of `action`, `client_id` and then either `timestamp` (for `signature getnonce`) or the `nonce` (for every other signed call). Login's revoke and the data client's signed endpoints share the one implementation, and both are pinned by known-answer tests computed with `openssl dgst -sha256 -hmac`.

### Refresh serialization (`internal/cliauth/lock.go`, `resolve.go`)

Because the refresh token rotates, two processes refreshing from the same stored token race. One wins; the loser is either rejected or, worse, wins the write and persists a token the server has already superseded. Two layers guard against that.

1. **Mutual exclusion.** An advisory lock on `refresh.lock` in the config directory, plus an in-process mutex for concurrent MCP tool calls. A refresher re-reads the store after taking the lock and skips the network call entirely when somebody else has already rotated. A file lock was chosen over a purely optimistic scheme because it makes the common case, several agents waking on the same expired token, cost exactly one refresh instead of one refresh and several rejections. On Unix the lock is `flock`, on Windows `LockFileEx`; both are dropped by the system when the holder exits, so a crashed refresher never wedges the others. On platforms with neither (plan9, wasm) the lock is an exclusively created file that is presumed abandoned after 60 seconds, well above the 20-second OAuth timeout that is the longest a healthy holder keeps it.
2. **Re-read after rejection.** The lock is best effort: a network filesystem, a stolen stale lock or a wait that timed out can all defeat it. So when Withings rejects the refresh token, the store is read once more, and if another process rotated it in the meantime its saved credentials are used instead of reporting an auth failure. Only a rejection qualifies. A transient or network error never consumed the token, so there is nothing to adopt. Withings' grace period for the previous refresh token covers what is left.

A refresher waits at most 30 seconds for the lock. That is longer than the OAuth timeout, so a waiter outlasts one slow refresh in flight; past it the refresh goes ahead unlocked and leans on layer 2 rather than failing the command.

An access token is refreshed 60 seconds before it expires, so a token that is still valid but about to lapse mid-call is renewed first. `WITHINGS_TOKEN` is used as given and never refreshed; while it is set, `auth status` describes it (method `env`, nothing else known) and not the stored credentials it shadows.

### Credential store (`internal/cliauth/store.go`)

- The keyring is reached through `zalando/go-keyring` (macOS Keychain, Windows Credential Manager, Secret Service on Linux). Whether one is usable is probed by reading a key that does not exist, which exercises the backend without writing anything.
- The encrypted file is obfuscation at rest: the key sits next to it with mode 0600. It is clearly weaker than a keyring, and `wcli doctor` says so. `WITHINGS_KEYRING_BACKEND=file` forces it, for CI, headless machines and tests that must not touch or prompt a real keyring.
- The key is created through a temporary file that is hard-linked into place. Of two processes saving for the first time exactly one link succeeds and both then encrypt with that key; writing the key file in place would let the loser overwrite the key the winner's credentials were just sealed with. On a filesystem without hard links the fallback is an exclusive create.
- A key that exists but cannot be read, or has the wrong length, is reported and never replaced: a new key would make the existing credentials file undecryptable for good. Reading never creates a key.
- The credentials file is replaced through a synced temporary file and a rename, so a crash or a concurrent reader never sees a truncated file. That matters more than usual here, because the file holds a single-use rotating refresh token. On Windows a rename onto a file that another process has open fails transiently, so it is retried (10 attempts, 20 ms apart) rather than losing the rotated token.
- Deleting removes the credentials and then the key that sealed them. If the credentials cannot be removed the key is left alone, because they still need it. An orphaned key is removed as well.

### HTTP client and pagination (`internal/withingsapi/client.go`)

- The default host is Withings' EU cloud.
- Two bearer endpoints switch to a signed call for certain inputs: `heart get` with `signal_token`, and `notify subscribe` with `appli` 53. The registry's `signature_when` records the condition.
- A read-only call gets three attempts in total, with a delay that doubles. A rejected token is refreshed once and the call repeated; that is safe even for a mutating call, because the rejected request did nothing.
- When the nonce for a signed call cannot be fetched, the error says which call it was for; the failure itself is about `signature getnonce`, usually the client id or secret.
- `--dry-run` redacts the credentials the client adds and every caller-supplied value that is itself a secret (`signature`, `client_secret`, `refresh_token`, `code`, `access_token`, `signal_token`, `recovery_code`).
- A transport error quotes the request URL. That is safe to print: secrets travel in the form body and the `Authorization` header.
- `more` is an integer on `measure getmeas` and a boolean everywhere else, so it is read as "truthy".
- A list that is an object keyed by timestamp (the intraday `series`) becomes one record per key in ascending order, with the key added as `timestamp`. An endpoint without a list key yields one record per page: the body.
- The count of requests in a stream includes a request that failed.
- An offset that has been requested before, whether the same one again or a cycle, stops the walk. Comparing with the previous offset alone would miss a cycle, and the walk would re-emit records and burn the rate limit up to the page cap.

### Parameters and dates (`internal/withingsapi/params.go`)

- A default `YYYY-MM-DD` window is counted in calendar days, not hours. Subtracting 168 hours from local midnight lands on the wrong date across a daylight-saving change.
- An 8-digit number that is a valid compact date, such as `20261101`, is rejected as ambiguous: it is a date somebody forgot the dashes in. Read as unix seconds it would be a moment in August 1970, and the query would silently return nothing. Other digit strings (`20261301`, `99999999`) are plain seconds.
- A required parameter with exactly one documented value (`response_type=code`) is filled in for the caller.
- Registry parameters marked `auth_param` are added by the client and never accepted from the caller; `enum_open` marks an enum whose documented list is known to be incomplete, so other values pass.

### Decoded measures (`internal/withingsapi/measures.go`, `curated.go`)

- The measure type table is every type the vendor document lists (API-ENDPOINTS.md section 9), and a test keeps it in step with the registry's `meastype` enum. Two more, 158 and 159 (Nerve Health Score left and right foot), are named only by the Body Scan guide page; they are in the table so that they decode by name, and outside the registry enum, which mirrors the vendor document. A unit of `code` marks a classification, not a quantity; its `meaning` is decoded where known (type 130, atrial fibrillation).
- Type ids that are not in the table do appear in responses. They get the key `type_<id>` and no unit instead of an error.
- Each record keeps the raw value and exponent, so nothing is lost to the conversion. `category` 1 is a real measure, 2 a user objective.
- The power of ten is capped at 64 (Withings uses -9 to 3). Past the cap the value is returned unscaled: nothing real is near it, and a corrupt response must not make the tool build a gigabyte-long number. A value that is not an integer, which is not documented, is scaled as a float rather than failing.
- Without a start date or `last_update` the measure commands look back 30 days.
- **Attribution (`attrib_name`, `ambiguous`).** `attrib` is a vendor code (API-ENDPOINTS.md section 9). Each decoded record repeats it as a short stable name: 0 and 8 `device` (8 is documented as "same as 0"), 1 `device_ambiguous`, 2 `manual`, 4 `manual_at_creation`, 5 `bpm_auto`, 7 `confirmed`, 15 `guided_conditions`. A code outside the table keeps its number and gets no name. `ambiguous` is a plain boolean, true only for 1, because that is the one case where the value may be another person's and a caller must not report it as the user's.
- **The ambiguity warning.** A page (or the `--all` summary line) that holds an ambiguous group carries `warnings`: one entry with `code` `ambiguous_attribution`, the affected `grpids`, and a `resolve` sentence naming the call that settles a group, `measure confirmuser` with `grpid` and `is_confirmed`. The sentence is built through `BuildOpts.Invoke`, the same split `BuildOpts.Label` makes for parameter names: the CLI supplies `wcli measure confirmuser --grpid N --is-confirmed=true` (a boolean flag needs `=`, or cobra would read `false` as a positional argument), and the MCP server supplies nothing, so the default wording names the tool `withings_measure_confirmuser` and its arguments and never a flag. `confirmuser` is a mutating partner endpoint, so the warning says so; whether Withings accepts it from an ordinary application is unverified.
- **Weigh-ins (`weighins.go`).** One step on the scale can arrive as several measure groups with different `grpid`s. `weighins` regroups the flat records, so every decoding rule above applies unchanged. The grouping rule: groups are one weigh-in when they share the device (`deviceid`, or `hash_deviceid` when that is all there is), the timestamp to the second, the category and the `attrib` value. Timestamp plus device is the baseline; the rest are guards.
  - Category keeps a goal apart from a measurement.
  - `attrib` keeps, say, a confirmed group apart from an unconfirmed one taken in the same second.
  - A group without a device (a manual entry) is never merged: nothing ties two manual entries of the same second together, and one manual entry is already one group.
  - An ambiguous group (`attrib` 1) is never merged, not even with another ambiguous group of the same device and second. Two such groups may be two different people, and `confirmuser` works per `grpid`, so each must stay addressable on its own. The price is that an ambiguous multi-group weigh-in shows as several flagged weigh-ins until it is confirmed.
- **Readings inside a weigh-in.** `readings` is keyed by measure key and keeps the order Withings sent (a hand-written ordered object, because a Go map would sort the keys and put `basal_metabolic_rate` before `weight`). The three per-segment types (173, 174, 175) are nested under `segments` by limb name, or `position_<code>` when the code has no name, so limbs cannot overwrite each other and an unknown zone is not lost. Any other type that arrives with a `position` stays a plain reading that carries `position` and `position_name`, because a live BodyFit tags its whole-body values with one position (6 `between_legs`, and the undocumented 7 for the two water masses); only when a second, different position arrives for the same key does that reading become `segments` too. An unknown type id is `type_<id>`. The first value for a key (or for a limb) wins its place; any later value for the same slot, and a positioned value for a key that began unpositioned or the reverse, goes to `duplicates` with its key, so nothing is ever dropped.
- **Weigh-ins and pages.** A weigh-in can straddle a page boundary. One call is one page and cannot hold measures back, because the offset is Withings'; the documentation says so. `--all` holds back the measures of the last second on a page whenever more pages follow and prepends them to the next page, so a split weigh-in is emitted once and whole. `--latest` reads every page, groups, and returns the single weigh-in with the newest timestamp (the first one seen on a tie).
- **Units (`units.go`).** `units=imperial` converts by the metric unit of the measure type: kg to lb (1 lb = 0.45359237 kg exactly), m to in (1 in = 0.0254 m exactly) with a `feet_inches` split, °C to °F (x 9/5 + 32), m/s to ft/s (1 ft = 0.3048 m exactly). Everything else is left alone: percentages, bpm, mmHg, ms, years, kcal/day, scores, concentrations, ml/min/kg and unitless values have no imperial form a person would expect. The arithmetic is exact (`math/big.Rat` over the decoded decimal string), and the result is rounded once, half away from zero, to 2 decimal places, then printed through the same `Decimal` helper, so trailing zeros are dropped. Two decimals of a pound is finer than the gram resolution most scales report. `feet_inches` is derived from the rounded inches (in hundredths), so feet x 12 + inches always equals `value`. A converted record carries `metric:{value,unit}` and still `raw`, so the conversion loses nothing; an unconverted record has no `metric`. A value that is not a decimal number is left unconverted. Pulse wave velocity (m/s) is deliberately not converted: it is a clinical measure that is quoted in m/s in every reference range and report, so ft/s would be a number nobody can interpret. The conversion table therefore has no m/s entry at all.
- **Undocumented codes (`note`).** Type 139, atrial fibrillation from PPG, is a classification like type 130, but Withings publishes a value table for 130 only (DEVICE-READINGS.md). Reusing the 130 table would be a guess presented as fact, and a bare `"value":1,"unit":"code"` looks decoded when it is not. So a 139 record carries no `meaning` and a `note` that says the code is undocumented and must not be read with the 130 table. The device-readings test requires every measure type whose unit is `code` to carry either a meaning or such a note.
- **`--latest` and ambiguity.** `--latest` reads every page of the window and returns only the newest record per type (or the newest weigh-in). An ambiguous group that is older than what is returned would otherwise vanish without trace, although it may be this user's real latest reading under someone else's name, or the reverse. The warning is therefore computed over everything that was fetched, not over what is returned; the message says how many of the listed groups are "not among the records returned".
- **Model ids on measures.** A measure group's `model_id` (spelled `modelid` in the Program Member ID guide's sample) is kept on the record and on the weigh-in, with `model_name` beside it when the id is documented.
- `whoami` makes no request. Withings has no profile endpoint for public applications (`user get` is partner-only), so the user id from the token response is all there is.

### Decoded reads (`internal/withingsapi/decoded.go`, `codes.go`, `models.go`, `workout_categories.go`)

Before these commands existed, only measures were decoded. Activity, workouts, sleep, ECG and stethoscope data were reachable only through the raw commands, whose output is correct but not readable: bare category and state numbers, durations and distances without units, epoch seconds, and time series as JSON objects keyed by epoch strings that the caller has to sort and reassemble. Each decoded command fixes that for one endpoint and keeps the raw command untouched.

- **Names.** `activity`, `intraday`, `workouts`, `nights`, `sleep-stages`, `ecg`, `ecg-signal`, `stethoscope`, `stethoscope-signal`. None may equal a service name, because `wcli sleep` and `wcli heart` are the raw service groups; a test checks it. The MCP tool name replaces `-` with `_` (`withings_sleep_stages`).
- **One table per command.** A `listCommand` (or `signalCommand`) holds the endpoint, the output list key and a `[]DecodedField` mapping each Withings field to its output key and unit. The parameters, the description, the decoding and the device-readings test all read that table, so a field cannot be decoded but undocumented, or documented but not requested.
- **Units in the key.** A field with a unit is renamed `<field>_<unit>` (`soft` to `soft_seconds`, `distance` to `distance_m`, `hr_average` to `hr_average_bpm`). A `{value, unit}` object per field, as the measure records use, would triple the size of an intraday or sleep series; a suffix costs nothing and cannot be separated from its value. Counts, scores, ratios and indices keep their name. The four heart-rate zone durations also carry the zone's name (`hr_zone_0_light_seconds`). Intraday `stroke` and `pool_lap` become `strokes` and `pool_laps`, the spelling the workout endpoint uses.
- **Imperial adds, never replaces.** `units=imperial` adds a second key beside each distance and temperature (`distance_mi`, `distance_ft` on intraday where a minute covers metres, `pool_length_yd`, `..._fahrenheit`), rounded like the measure conversions, and the metric key stays. So a caller written against metric output keeps working.
- **Codes.** Every coded value keeps its number and gains a sibling name from the tables in API-ENDPOINTS.md: workout `category_name` (the vendor's own label, 159 categories), sleep `state_name`, `afib_name` and `afib_details_name`, `wearposition_name` / `position_name` (the measure position table, now complete to code 31), `attrib_name`, `brand_name`. On sleep records Withings' `model` is a device class (16 or 32), so its name is `model_type` (`tracker`, `sleep_monitor`) and `model_name` stays reserved for the product. A code with no documented name gets no name field; nothing is guessed. `vhd` and the stethoscope signal's `format`, `size`, `resolution`, `channel` and `duration` (no unit stated) have no documentation at all and are passed through as they are.
- **Latest of two same-second weigh-ins.** `--latest` takes the newest weigh-in, and of two with the same timestamp the one with more readings. A live BodyFit reports each step twice: under `attrib` 0 with every reading and under the undocumented `attrib` 10009 without weight and fat ratio. Counting readings picks the complete one without giving 10009 a meaning.
- **Device names.** `models.go` holds one table from model id to product name: the `user getdevice` table of API-ENDPOINTS.md section 13, plus the three ids that only the workout table has (13, 62, 1064). Where the two vendor tables disagree on a label the getdevice one wins. `ModelName` is the only lookup, used by `devices`, the measure records and every decoded read. BodyFit is id 20, which no vendor table lists: it was read from a live `getmeas` response on 2026-12-02. Body Scan 2, Body Smart and BeamO Pro have no documented id, so no id is invented for them: an unknown model keeps `model` and `model_id` exactly as received, gets no `model_name`, and no code path branches on the model.
- **Lists instead of keyed objects.** The intraday `series` becomes `samples`, sorted by time, with the key kept as `timestamp`. In `sleep-stages`, every field of a segment whose value is an object keyed only by integers becomes a list of `{time, timestamp, value}` sorted by time; that covers the ten documented fields and any Withings adds later. Segments are sorted by start. `night_events` (offsets chained per event type) becomes one list of `{time, event, event_name, offset_seconds}` with the offsets already summed.
- **Times.** RFC 3339 in the record's own timezone when it has one (activity, workouts, nights, stethoscope recordings), otherwise UTC (`intraday`, `sleep-stages`, `ecg`, the signals: their responses carry no timezone). A timezone name that does not load falls back to UTC. `duration_seconds` on a workout or sleep segment is end minus start.
- **Nothing is dropped, nothing is invented.** A field outside the table is kept under Withings' own name after the known ones. A field that is absent or null is absent. A value of an unexpected type (a string where a number belongs) is passed through under the decoded key rather than failing the page.
- **Windows.** The decoded commands take `start`/`end` (and `last_update`/`offset` where the endpoint has them) and hand them to the endpoint's own `BuildParams`, so validation, default windows, the default `data_fields` and the 24-hour rule are the registry's, with the labels translated back to the decoded names. `intraday` given only one end of a window completes it to 24 hours, because the raw endpoint would otherwise ignore the lone bound. `--all` walks pages, or 24-hour chunks, through the same `Client.walk` the raw `--all` uses.
- **ECG signal.** `ecg-signal` exposes only the bearer-token mode of `heart get`; the signed `signal_token` mode is a partner variant and stays raw.

### The device-readings guard (`internal/withingsapi/device_readings_test.go`)

`internal/withingsapi/data/devices.json` is the machine-readable form of DEVICE-READINGS.md: 27 devices, 331 readings, each mapped to a measure type or to an endpoint and field. `TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand` walks all of it. A `getmeas` reading passes when its type has a key of its own (not `type_<id>`), a unit that agrees with the table or a stated reason for having none, a meaning or an "undocumented" note when it is a code, and, per segment, a name for every position, checked by running `measures` and `weighins` against a fake. An endpoint reading passes when a decoded command reads that endpoint, requests the field by default, returns it under the documented key from a fixture, mentions the key in its description and carries the right unit. Exceptions are data in the test, each with its reason: the five readings Withings does not confirm, the six devices with no documented model id, and the one reading with no decoded command (`answers get`, partner survey answers). A stale exception fails the test. The gap this test found when it was written: types 158 and 159 (Nerve Health Score left and right foot, named only on the Body Scan guide page) printed as `type_158` and `type_159`.

### Commands and stdout (`cmd/wcli`)

- Parameters are validated and normalized before credentials are resolved, so a bad invocation is a usage error whether or not the caller is logged in.
- A deprecated endpoint is tagged in its title. Cobra's own `Deprecated` field is not used, because it prints prose to stdout.
- Vendor descriptions are full of back-quoted words, which pflag would read as the placeholder name of a flag's value; they are turned into apostrophes in flag help. A flag's help spells out at most 16 enum values; longer lists are in `wcli schema`.
- Bare `wcli <service>` lists the service's actions as JSON instead of help prose.
- Once an `--all` stream has started, stdout has committed to NDJSON. A later failure, a panic included, is folded into the summary line, and the error is reported on stderr only, with the mapped exit code. "Nothing emitted and at most one request" means the first page never arrived, stdout is still empty, and the ordinary envelope is printed.
- `mcp serve` hands stdout to the MCP transport for the whole session. A failure there, and a panic, go to stderr only, because a client could mis-parse an envelope as a JSON-RPC message. The host closing stdin or cancelling is the normal end of a session and exits 0 silently. The SDK reports a closed stream with an unexported "server is closing" error, so that is recognised by its message as well as by the EOF and context sentinels.
- A panic exits 1 with an `internal` envelope. Left to Go it would print a stack trace and exit 2, which is the `auth` exit code.
- `--config` is exported as `WITHINGS_CONFIG_DIR` before any command runs, so everything that resolves the config directory, the MCP server included, honours it without plumbing.
- `--version` output is handed to cobra as a template, so template delimiters in the build metadata are defused.
- SIGTERM is handled on Unix only; on other systems only the interrupt signal is.

### Doctor (`cmd/wcli/cmd_doctor.go`)

`doctor` always exits 0 and reports each check as JSON, so an agent can branch on the results.

- The network check talks to the same base as every other command, so an override is what gets diagnosed. Any HTTP response counts: the point is DNS, TLS and routing, not the status.
- The clock check compares the local clock with the `Date` header, taken as stamped mid-request. More than 60 seconds of skew is flagged: token expiry is tracked on the local clock and refreshed 60 seconds early, and signed requests carry a timestamp, so a clock further out causes spurious auth failures.
- The token check first resolves a token the way every data command does (refreshing one that is due), then asks Withings with the cheapest authenticated call, `user getdevice`, which needs only `user.info`. The answer is in the body's status, not the HTTP status.

### MCP server (`internal/mcpserver`)

- The API client is built on every tool call, so credentials are resolved fresh and a credential problem is that call's error, not a startup failure.
- A tool failure rides inside the result (`isError`), never as a protocol error, so the model always sees it and can correct itself. A panic in one tool becomes that call's `internal` envelope and the session lives on.
- Arguments are decoded with exact numbers: Withings ids can exceed 2^53.
- Every endpoint tool takes `dry_run`, read-only ones too: it shows the request a call would send.

### Output (`internal/output`, `internal/envelope`)

- stderr is sanitized so it is safe to feed back into a model's context. Removed: ANSI escape sequences, C0 and C1 control characters except newline and tab, zero-width characters and direction marks (U+200B to U+200F), bidirectional embeddings and overrides (U+202A to U+202E), bidirectional isolates (U+2066 to U+2069) and the byte order mark (U+FEFF). A sanitizing writer reports the length of the input it was given, not of the shorter output, or `io.Copy` would treat it as a short write.
- An NDJSON stream always ends with a summary object, so a caller can tell a finished stream from a truncated one.
- An error wrapped with `%w` keeps its kind when it is turned into an envelope. If the envelope itself cannot be marshalled, a hand-built `internal` envelope is printed rather than nothing.
- Exit codes are stable; agents key retries and escalation off them.

### Test doubles

- `cmd/wcli/e2e_test.go` holds `strictWithings`, an in-process Withings that behaves like the documented API and refuses everything the real one would, plus everything a correct client never sends: an unknown or repeated parameter, a wrong content type, a query string, a reused nonce, a reused authorization code, a superseded refresh token. Each violation fails the test and is answered with an error status, so the CLI fails too. Every grant rotates both tokens and kills the previous pair at once. `TestEndToEndLifecycle` drives the real command tree against it for a whole account lifecycle (headless login, a data call, a server-side expiry with refresh and retry, a proactive refresh, a paginated stream, a signed call, doctor, logout with revoke) and checks at the end that no secret the fake ever issued reached stdout or stderr.
- The `withingsapi` tests pin `time.Local` to UTC, because date-only inputs are read in the local zone, and point the config directory at a temporary one, because error hints consult the stored grant.
- The vendor OpenAPI document keys each operation by its URL padded with spaces (several actions share a URL) and names the action in the description of the `action` parameter; the registry coverage test reads it that way.
- `internal/output` tests build invisible and control characters from `\u` escapes. A literal byte order mark anywhere but the start of a Go file does not compile.

### The comment guard (`internal/repolint`)

`TestRepositoryHasNoComments` walks the repository (skipping `.git`, `.claude` and `dist`) and fails with `file:line` for every comment in a hand-written file.

- **Go** is parsed with `go/parser`, so `//` inside a string is never mistaken for a comment. Allowed: `//go:build`, `//go:embed`, `//go:generate`, `//nolint`, `//lint:ignore`, the `// Output:` block of an `Example` function in a test file, and any file carrying the standard `// Code generated ... DO NOT EDIT.` marker.
- **Shell** (`*.sh`, `*.bash`): a `#` that starts a word outside quotes is a comment. The first-line shebang is allowed. `$#`, `${VAR#prefix}` and a `#` inside a word are not comments.
- **YAML** (`*.yml`, `*.yaml`): a `#` at the start of a line or after whitespace, outside quoted scalars, is a comment. The one exception is the version tag after a 40-hex pinned action on a `uses:` line. The body of a block scalar (`run: |`) is scanned as shell, so a comment in an embedded script counts.
- **Makefile**: any unescaped `#` outside a recipe is a comment, except a `## description` on a target line; recipe lines are scanned as shell.
- **JSON** (`*.json`, `*.jsonc`): `//` and `/*` outside strings.
- Out of scope: Markdown, `.gitignore`, `go.mod`, `go.sum`, `LICENSE`, and the vendor document `internal/withingsapi/testdata/withings-openapi.yaml`.

## Verification status

v0.4.1 is verified against the vendor OpenAPI document (`TestRegistryCoversVendorSpec`) and a strict in-process fake Withings that rejects requests the spec would not accept (`TestEndToEndLifecycle`). On 2026-12-02 the login and the decoded reads were run against one live account with a BodyFit scale, and Withings accepted the `http://localhost:8989/callback` Callback URL for that app. Whether it does for every app is unconfirmed; the headless `auth login --print-url` / `--code` flow works with whatever callback URL the app has registered and is the fallback.

## Package layout

```
cmd/wcli/          # package main: root, auth, doctor, schema, mcp, generated endpoint and curated commands
internal/withingsapi/  # registry (data/endpoints.json), parameter normalizer, HTTP client, curated decoders
internal/cliauth/      # OAuth2 flow, keyring and encrypted-file store, token refresh, request signature
internal/envelope/     # error envelope, kinds, exit codes
internal/output/       # JSON/NDJSON writers, stderr sanitizer
internal/mcpserver/    # MCP tools generated from the registry
internal/repolint/     # the comment guard: TestRepositoryHasNoComments and its scanners
```
