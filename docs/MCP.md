# MCP server

`wcli mcp serve` runs a [Model Context Protocol](https://modelcontextprotocol.io)
server on stdio, built with the official
[`modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk).
Its tools are generated from the same endpoint registry
(`internal/withingsapi/data/endpoints.json`) that generates the
`wcli <service> <action>` commands and the `wcli schema` manifest, so
the three cannot drift apart. The tables below were generated from
`wcli schema` and a `tools/list` call against the binary
(`0.4.1`); regenerate them the same way, as shown at
[the bottom of this file](#example-session).

```sh
wcli mcp serve                          # public, read-only tools
wcli mcp serve --allow-write            # plus public mutating tools
wcli mcp serve --partner                # plus partner read-only tools
wcli mcp serve --allow-write --partner  # every tool there is
```

No flag combination exposes an endpoint whose response contains tokens, a
client secret or an authorization code; see
[Endpoints that are never tools](#endpoints-that-are-never-tools).

The server uses the credentials stored by `wcli auth login` (or
`WITHINGS_TOKEN`). On a host with no browser, such as a NAS or a container,
log in from the chat instead with `withings_auth_begin` and
`withings_auth_complete`; see
[Logging in on a headless host](#logging-in-on-a-headless-host). stdout belongs to the MCP
transport. A one-line banner goes to stderr, for example
`wcli MCP server on stdio (allow-write=true, partner=true)`.

## Registering with a client

Claude Code:

```sh
claude mcp add withings -- wcli mcp serve
claude mcp add withings-rw -- wcli mcp serve --allow-write
```

Claude Desktop (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "withings": {
      "command": "wcli",
      "args": ["mcp", "serve"]
    }
  }
}
```

Listed in the official [MCP Registry](https://registry.modelcontextprotocol.io)
as `io.github.withingscli/wcli`. Each release also carries an MCP bundle,
`wcli_X.Y.Z.mcpb`, for clients that install bundles (Claude Desktop:
Settings, Extensions, "Install extension"). The bundle runs `wcli mcp serve`
with no flags, so it is read-only. It contains its own copy of `wcli` and
does not put it on your `PATH`. When installed it asks for the client ID and
client secret of your Withings app (`user_config.client_id`, and
`user_config.client_secret` marked sensitive) and passes them to the server
as `WITHINGS_CLIENT_ID` and `WITHINGS_CLIENT_SECRET`; then log in from the
chat (see [Logging in on a headless host](#logging-in-on-a-headless-host)),
or install `wcli` as well and run `wcli auth login` once in a terminal.
On macOS the Keychain may ask once whether the bundled copy may read the
stored credentials.

Any other stdio client: command `wcli`, arguments `mcp`, `serve` and the
flags you want. Use the binary's absolute path if the client does not inherit
your `PATH`. To use the encrypted-file store or a non-default config
directory, set `WITHINGS_KEYRING_BACKEND` / `WITHINGS_CONFIG_DIR` in the
client's `env` block for the server.

## Logging in on a headless host

`wcli auth login` needs a browser on the machine running `wcli` that can
reach a loopback listener there. A server hosted headless (a NAS or a
container that runs MCP servers and exposes them over HTTP, such as
mcphost) has neither, and the person using it is on another device. The
paste-back login covers that case.

**Setup, once:**

1. Create an app at <https://developer.withings.com> and set its Callback
   URL to `http://localhost:8989/callback`, exactly. (Use another URL by
   setting `WITHINGS_REDIRECT_URI` on the server and registering that one
   instead.) The page never has to load; only its address matters. A
   localhost Callback URL keeps the app in Withings' development mode,
   which allows 10 users; fine for personal use.
2. Give the server the app's credentials as environment variables,
   `WITHINGS_CLIENT_ID` and `WITHINGS_CLIENT_SECRET`. For the bundle, that
   means filling in the client ID and secret fields in the MCP host's
   settings for this server. Nothing else reads them: no tool accepts a
   client ID or secret as an argument, so the secret never enters the
   agent's context.
3. Make sure the config directory is writable: `WITHINGS_CONFIG_DIR`, or
   `HOME` (the default directory is under it). On a NAS or in a container
   there is no OS keyring, so the credentials go to the encrypted file in
   that directory (`WITHINGS_KEYRING_BACKEND=file` forces it). Nothing is
   written anywhere else, so a read-only root filesystem is fine.

**Flow:**

1. The agent (or the host's "Sign in" button) calls `withings_auth_begin`
   (optional `scopes`, comma or space separated, default
   `user.info,user.metrics,user.activity`; optional `demo` for the
   Withings demo user). The server saves a pending login and returns the
   link plus instructions to relay.
2. The user opens `authorize_url` on any device and approves. The browser
   is sent to `http://localhost:8989/callback?code=...&state=...`, which
   fails to load. That is expected.
3. The user copies the full address from the address bar, and it goes to
   `withings_auth_complete` as `redirect_url`. **Paste the address within
   30 seconds**: Withings authorization codes expire 30 seconds after the
   redirect, and work only once. The link itself can be opened for an
   hour. The server checks the state, exchanges the code, and stores the
   tokens (and the app credentials, so refresh keeps working if the env
   vars are later removed).

Example exchange, from the real server talking to a local fake token
endpoint (**the user id and times are illustrative**):

```json
→ {"name":"withings_auth_begin","arguments":{}}
← {"authorize_url":"https://account.withings.com/oauth2_user/authorize2?client_id=your-client-id&redirect_uri=http%3A%2F%2Flocalhost%3A8989%2Fcallback&response_type=code&scope=user.info%2Cuser.metrics%2Cuser.activity&state=telTPGjgJ_jpzbow8Qja9zyXbC1zUlSWkFurNnlRsF8","redirect_uri":"http://localhost:8989/callback","expires_at":"2026-12-13T20:43:40Z","instructions":"Ask the user to open authorize_url in a web browser on any device (phone or laptop), sign in to Withings and approve access. Withings then sends the browser to http://localhost:8989/callback?code=...&state=...; that page will fail to load, which is expected (nothing is listening there). Ask the user to copy the full address from the browser's address bar and give it to you straight away: the code in that address expires 30 seconds after the redirect, so it must be passed back within 30 seconds of approving. Then call withings_auth_complete with that address as redirect_url. The link can be opened until 2026-12-13T20:43:40Z (1 hour); after that, or if the code expired, call withings_auth_begin again."}
→ {"name":"withings_auth_complete","arguments":{"redirect_url":"http://localhost:8989/callback?code=a1b2c3d4&state=telTPGjgJ_jpzbow8Qja9zyXbC1zUlSWkFurNnlRsF8"}}
← {"backend":"encrypted-file","demo":false,"expires_at":"2026-12-13T22:43:40Z","method":"oauth","refreshable":true,"scopes":["user.info","user.metrics","user.activity"],"stored":true,"userid":"12345678"}
```

`withings_auth_status` then reports `"authenticated":true`. It also reports
`app_credentials`: where `withings_auth_begin` would take the app
credentials from (`env`, `stored`, or `null` when it would fail), and, while
not logged in, a `hint` with the next step.

Failures are envelopes like every other tool's. The ones specific to this
flow:

| reason | kind | meaning |
|---|---|---|
| `missing_app_credentials` | `config` | neither `WITHINGS_CLIENT_ID`/`WITHINGS_CLIENT_SECRET` (both, or neither) nor stored credentials provide the app credentials; set them in the host's settings |
| `invalid_redirect_uri` | `config` | `WITHINGS_REDIRECT_URI` is not an absolute http(s) URL |
| `pending_save` | `config` | the config directory is not writable |
| `no_pending_authorization` | `auth` | `withings_auth_complete` without a prior `withings_auth_begin` (or after it already succeeded) |
| `authorization_expired` | `auth` | more than an hour since `withings_auth_begin` |
| `state_mismatch` | `auth` | the address is from a different or older attempt; use the newest link |
| `authorization_denied` | `auth` | the user clicked Deny |
| `invalid_redirect_url` | `usage` | the pasted text is not a redirect address with a code (a bare code is refused, because its state cannot be checked) |
| `app_credentials_changed` | `config` | the client ID changed between begin and complete |
| `code_exchange_failed` | `auth` | Withings refused the code: more than 30 seconds passed since the redirect, it was already used, or the client secret or Callback URL is wrong. Start over with `withings_auth_begin` |

A code refused this way looks like this:

```json
{"error":{"kind":"auth","code":2,"reason":"code_exchange_failed","message":"Withings exchange request failed with status 503: Invalid Params: invalid code","hint":"Withings refused the authorization code (it expires 30 seconds after the redirect and works only once): call withings_auth_begin to start over, have the user approve again and pass the new address within 30 seconds. If it keeps failing, check that WITHINGS_CLIENT_SECRET is the app's current client secret and that http://localhost:8989/callback is the app's Callback URL"}}
```

### Offered without asking

The agent does not have to know about step 1. When the app credentials are
configured, a data tool called without a usable login (`no_credentials`,
`refresh_token_rejected` or `token_expired`) answers with the same login
`withings_auth_begin` would return, under a `login` key next to the error,
so the first failed call already carries the link to show the user:

```json
{"error":{"kind":"auth","code":2,"reason":"no_credentials","message":"no Withings credentials are configured","hint":"the user is not logged in to Withings: show them login.authorize_url and follow login.instructions (they open it, approve, and paste back the address their browser lands on within 30 seconds; then call withings_auth_complete with it as redirect_url), then retry this tool"},
 "login":{"authorize_url":"https://account.withings.com/oauth2_user/authorize2?client_id=your-client-id&...","redirect_uri":"http://localhost:8989/callback","expires_at":"2026-12-13T20:43:40Z","instructions":"..."}}
```

A data tool never replaces a login in flight: while a pending login for the
same app and redirect URI has not expired, its link is handed out again,
whatever scopes it asked for, so tools called together get the same link and
a login begun with `withings_auth_begin` keeps working while the user
approves it. An explicit `withings_auth_begin` always starts afresh. Without
app credentials, or if no link can be made, the error keeps its usual hint.

**Security notes.** The client secret only ever comes from the server's
environment or its credential store. The authorization code does pass
through the agent, but it is single-use, expires 30 seconds after the
redirect, and cannot be exchanged without the client secret. The `state` is
32 random bytes, saved only on the server (`login-pending.json` in the config
dir, mode `0600`, no secrets, the same record `wcli auth login --print-url`
uses), and checked before anything else in the pasted address is trusted.

The same flow exists on the CLI as `wcli auth begin` and
`wcli auth complete <redirect-url>` (or `-` to read the address from stdin).

## What each flag combination exposes

| Flags | Tools | Contents |
|-------|-------|----------|
| (none) | 37 | 17 decoded tools, 4 auth and diagnostic tools, 16 public read-only endpoints |
| `--allow-write` | 41 | plus 4 public mutating endpoints |
| `--partner` | 52 | plus 15 partner read-only endpoints |
| `--allow-write --partner` | 78 | plus 22 partner mutating endpoints (they need both flags) |

That is 21 fixed tools plus 57 of the 63 endpoints. The
default is deliberately small and safe: a session cannot change anything at
Withings unless it was started with `--allow-write` (the two login tools only
change the credentials stored on the server). Partner endpoints need
a Withings partner or enterprise contract; an ordinary app is refused by them,
so leave `--partner` off unless you have one.

Calling a tool the session does not expose is a JSON-RPC protocol error, not a
tool result:

```json
{"jsonrpc":"2.0","id":3,"error":{"code":-32602,"message":"unknown tool \"withings_notify_subscribe\""}}
```

`withings_version` reports which classes the running session exposes
(`allow_write`, `partner`).

## Tool list

### Decoded, auth and diagnostic tools (always present, 21)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_measures` | `wcli measures` | `category`, `end`, `last_update`, `latest`, `offset`, `start`, `types`, `units` |
| `withings_weight` | `wcli weight` | `category`, `end`, `last_update`, `latest`, `offset`, `start`, `units` |
| `withings_body` | `wcli body` | `category`, `end`, `last_update`, `latest`, `offset`, `start`, `units` |
| `withings_bp` | `wcli bp` | `category`, `end`, `last_update`, `latest`, `offset`, `start`, `units` |
| `withings_weighins` | `wcli weighins` | `category`, `end`, `last_update`, `latest`, `offset`, `start`, `types`, `units` |
| `withings_devices` | `wcli devices` | none |
| `withings_goals` | `wcli goals` | `units` |
| `withings_whoami` | `wcli whoami` | none |
| `withings_activity` | `wcli activity` | `end`, `last_update`, `offset`, `start`, `units` |
| `withings_intraday` | `wcli intraday` | `end`, `start`, `units` |
| `withings_workouts` | `wcli workouts` | `end`, `last_update`, `offset`, `start`, `units` |
| `withings_nights` | `wcli nights` | `end`, `last_update`, `offset`, `start`, `units` |
| `withings_sleep_stages` | `wcli sleep-stages` | `end`, `start` |
| `withings_ecg` | `wcli ecg` | `end`, `offset`, `start` |
| `withings_ecg_signal` | `wcli ecg-signal` | `signalid`*, `with_filtered`, `with_intervals` |
| `withings_stethoscope` | `wcli stethoscope` | `end`, `offset`, `start` |
| `withings_stethoscope_signal` | `wcli stethoscope-signal` | `signalid`* |
| `withings_auth_status` | `wcli auth status` | none |
| `withings_auth_begin` | `wcli auth begin` | `demo`, `scopes` |
| `withings_auth_complete` | `wcli auth complete` | `redirect_url`* |
| `withings_version` | `wcli version` | none |

**Prefer the decoded tools to the endpoint tools.** Each one requests every
documented field and returns records that need no lookup table: RFC 3339
times, the unit in the field name or beside the value, a name next to every
numeric code (the number is always kept), and lists where Withings sends
objects keyed by timestamp. A code or field Withings does not document is
passed through unchanged, never dropped.

`withings_measures`, `withings_weight`, `withings_body` and `withings_bp`
return `{measures:[...], count, more, offset, timezone, updatetime, window, units, warnings?}`
with one record per measure and `value x 10^unit` already applied. Prefer them
to `withings_measure_getmeas`. `withings_weighins` returns
`{weighins:[...], ...}` instead: one record per step on the scale, with the
measure groups of that weigh-in merged and every reading keyed by name
(per-segment readings nested by limb). Each record carries `attrib_name` and
`ambiguous`; when a result holds an ambiguous group it carries `warnings`,
whose `resolve` text names the `withings_measure_confirmuser` tool and its
`grpid` and `is_confirmed` arguments (that tool exists only in a session
started with `--allow-write --partner`). With `latest`, the warning also
covers an ambiguous group of the window that is older than the records
returned. `units` = `imperial` converts kg, m and °C to lb, in and °F and
keeps the metric value in `metric`; pulse wave velocity stays in m/s. A
record of type 139 (`afib_ppg_result`) carries a `note` saying its code is
undocumented, instead of a `meaning`.

| Tool | Reads | Result |
|---|---|---|
| `withings_activity` | `measure getactivity` | `{activities:[...], count, more, offset, window, units}`, one record per day |
| `withings_intraday` | `measure getintradayactivity` | `{samples:[...], count, window, units}`, a list sorted by time instead of an object keyed by epoch; at most 24 hours per call |
| `withings_workouts` | `measure getworkouts` | `{workouts:[...], count, more, offset, window, units}` with `category_name`, `start`, `end`, `duration_seconds` |
| `withings_nights` | `sleep getsummary` | `{nights:[...], count, more, offset, window, units}`, one record per night, `night_events` as a timed list |
| `withings_sleep_stages` | `sleep get` | `{model, model_type, segments:[...], count, window}` with `state_name` and every per-sample map as a sorted list; at most 24 hours per call |
| `withings_ecg` | `heart list` | `{recordings:[...], count, more, offset, window}` with `afib_name`, `afib_details_name`, `model_name` |
| `withings_ecg_signal` | `heart get` | one waveform: `signal`, `signal_unit`, `sampling_frequency_hz`, `duration_seconds`, `wearposition_name` |
| `withings_stethoscope` | `stetho list` | `{recordings:[...], count, more, offset, window}` |
| `withings_stethoscope_signal` | `stetho get` | one recording: `signal`, `signal_encoding`, `frequency_hz`, `position_name`, `model_name` |

On these, field names carry the unit (`_seconds`, `_m`, `_kcal`, `_bpm`,
`_ms`, `_percent`, `_celsius`, ...), and `units` = `imperial` adds a
converted key beside each distance and temperature (`_mi`, `_ft`, `_yd`,
`_fahrenheit`) while keeping the metric one. `model_name` is resolved from
one table of documented model ids; an undocumented model passes through
unnamed. Each tool's description lists every Withings field and the key it
becomes. `withings_auth_status` and `withings_whoami`
make no network call and return no secrets.

### Endpoint tools

One tool per Withings endpoint that returns no secrets, named
`withings_<service>_<action>`, grouped by the flags that expose them. Every
endpoint tool takes `dry_run`.

#### Public read-only: always present (16)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_oauth2_authorize2` | `wcli oauth2 authorize2` | `dry_run`, `mode`, `redirect_uri`*, `response_type`, `scope`*, `state`* |
| `withings_signature_getnonce` | `wcli signature getnonce` | `dry_run` |
| `withings_measure_getmeas` | `wcli measure getmeas` | `category`, `dry_run`, `enddate`, `lastupdate`, `meastype`, `meastypes`, `offset`, `startdate` |
| `withings_measure_getactivity` | `wcli measure getactivity` | `data_fields`, `dry_run`, `enddateymd`, `lastupdate`, `offset`, `startdateymd` |
| `withings_measure_getintradayactivity` | `wcli measure getintradayactivity` | `data_fields`, `dry_run`, `enddate`, `startdate` |
| `withings_measure_getworkouts` | `wcli measure getworkouts` | `data_fields`, `dry_run`, `enddateymd`, `lastupdate`, `offset`, `startdateymd` |
| `withings_heart_get` | `wcli heart get` | `dry_run`, `signal_token`, `signalid`, `with_filtered`, `with_intervals` |
| `withings_heart_list` | `wcli heart list` | `dry_run`, `enddate`, `offset`, `startdate` |
| `withings_stetho_get` | `wcli stetho get` | `dry_run`, `signalid`* |
| `withings_stetho_list` | `wcli stetho list` | `dry_run`, `enddate`, `offset`, `startdate` |
| `withings_sleep_get` | `wcli sleep get` | `data_fields`, `dry_run`, `enddate`, `meastypes`, `startdate` |
| `withings_sleep_getsummary` | `wcli sleep getsummary` | `data_fields`, `dry_run`, `enddateymd`, `lastupdate`, `offset`, `startdateymd` |
| `withings_user_getdevice` | `wcli user getdevice` | `dry_run` |
| `withings_user_getgoals` | `wcli user getgoals` | `dry_run` |
| `withings_notify_get` | `wcli notify get` | `appli`, `callbackurl`*, `dry_run` |
| `withings_notify_list` | `wcli notify list` | `appli`, `dry_run` |

#### Public mutating: `--allow-write` (4)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_oauth2_revoke` | `wcli oauth2 revoke` | `dry_run`, `userid`* |
| `withings_notify_revoke` | `wcli notify revoke` | `appli`, `callbackurl`*, `dry_run` |
| `withings_notify_subscribe` | `wcli notify subscribe` | `appli`*, `callbackurl`*, `comment`, `dry_run` |
| `withings_notify_update` | `wcli notify update` | `appli`*, `callbackurl`*, `comment`, `dry_run`, `new_appli`, `new_callbackurl` |

#### Partner read-only: `--partner` (15)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_oauth2_listusers` | `wcli oauth2 listusers` | `dry_run`, `offset` |
| `withings_user_get` | `wcli user get` | `dry_run`, `email`, `userid` |
| `withings_rawdata_get` | `wcli rawdata get` | `dry_run`, `enddate`*, `hash_deviceid`*, `offset`, `rawdata_type`*, `startdate`* |
| `withings_device_getfeatures` | `wcli device getfeatures` | `dry_run`, `model`*, `userid`* |
| `withings_dropshipment_getorderstatus` | `wcli dropshipment getorderstatus` | `customer_ref_ids`, `customerid`, `dry_run`, `enrich`, `order_ids` |
| `withings_order_getdetail` | `wcli order getdetail` | `customer_ref_ids`, `customerid`, `dry_run`, `order_ids` |
| `withings_survey_get` | `wcli survey get` | `dry_run`, `lang`, `surveyid`* |
| `withings_survey_list` | `wcli survey list` | `dry_run`, `offset` |
| `withings_survey_listusers` | `wcli survey listusers` | `dry_run`, `surveyid`* |
| `withings_answers_get` | `wcli answers get` | `dry_run`, `enddate`, `startdate`*, `surveyid`, `userid`* |
| `withings_nudge_get` | `wcli nudge get` | `dry_run`, `nudgeid`* |
| `withings_nudge_list` | `wcli nudge list` | `dry_run`, `offset` |
| `withings_nudgecampaign_get` | `wcli nudgecampaign get` | `dry_run`, `nudgecampaignid`* |
| `withings_nudgecampaign_list` | `wcli nudgecampaign list` | `dry_run`, `offset` |
| `withings_nudgecampaign_listusers` | `wcli nudgecampaign listusers` | `dry_run`, `nudgecampaignid`*, `offset` |

#### Partner mutating: `--allow-write --partner` (22)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_measure_confirmuser` | `wcli measure confirmuser` | `dry_run`, `grpid`*, `is_confirmed`* |
| `withings_user_addtorpm` | `wcli user addtorpm` | `assistance_onboarding`, `category`, `department`, `dry_run`, `external_ids`, `icdcodeids`, `programid`*, `sms_onboarding`, `userid`* |
| `withings_user_link` | `wcli user link` | `dry_run`, `mac_addresses`* |
| `withings_user_unlink` | `wcli user unlink` | `dry_run`, `mac_address`* |
| `withings_rawdata_activate` | `wcli rawdata activate` | `dry_run`, `enddate`, `hash_deviceid`*, `rawdata_type`* |
| `withings_rawdata_deactivate` | `wcli rawdata deactivate` | `dry_run`, `hash_deviceid`*, `rawdata_type` |
| `withings_device_disablefeature` | `wcli device disablefeature` | `dry_run`, `feature_name`*, `model`*, `userid`* |
| `withings_device_enablefeature` | `wcli device enablefeature` | `dry_run`, `feature_name`*, `model`*, `userid`* |
| `withings_device_endpartnerprogram` | `wcli device endpartnerprogram` | `dry_run`, `mac_address`*, `status`* |
| `withings_dropshipment_createorder` | `wcli dropshipment createorder` | `customerid`, `dry_run`, `order`*, `platformid`, `testmode` |
| `withings_dropshipment_delete` | `wcli dropshipment delete` | `dry_run`, `order_id`* |
| `withings_dropshipment_update` | `wcli dropshipment update` | `dry_run`, `order`*, `order_id`* |
| `withings_survey_activate` | `wcli survey activate` | `dry_run`, `surveyid`*, `userids`* |
| `withings_survey_deactivate` | `wcli survey deactivate` | `dry_run`, `surveyid`*, `userids`* |
| `withings_nudge_create` | `wcli nudge create` | `content`*, `dry_run`, `iconids`*, `model`*, `position` |
| `withings_nudge_delete` | `wcli nudge delete` | `dry_run`, `nudgeid`* |
| `withings_nudge_update` | `wcli nudge update` | `content`, `dry_run`, `iconids`, `model`, `nudgeid`*, `position` |
| `withings_nudgecampaign_addusers` | `wcli nudgecampaign addusers` | `dry_run`, `nudgecampaignid`*, `userids`* |
| `withings_nudgecampaign_create` | `wcli nudgecampaign create` | `dry_run`, `enddate`*, `max_display_count`*, `nudgeid`*, `startdate`* |
| `withings_nudgecampaign_delete` | `wcli nudgecampaign delete` | `dry_run`, `nudgecampaignid`* |
| `withings_nudgecampaign_removeusers` | `wcli nudgecampaign removeusers` | `dry_run`, `nudgecampaignid`*, `userids`* |
| `withings_nudgecampaign_update` | `wcli nudgecampaign update` | `dry_run`, `enddate`, `max_display_count`, `nudgecampaignid`*, `nudgeid`, `startdate` |

## Argument conventions

- **Names** are the vendor parameter names in snake_case, which are the CLI
  flags with `-` replaced by `_` (`--data-fields` is `data_fields`,
  `--last-update` is `last_update`).
- **Schemas are strict, and enforced**: every tool's input schema has
  `additionalProperties: false`, lists `required` arguments and carries enums
  where the registry has them. An argument the schema does not declare is
  rejected by every tool, the argument-less ones included, with an
  `unknown_param` usage error whose hint lists the valid names.
- **Dates** (`startdate`, `enddate`, `lastupdate`, `startdateymd`,
  `enddateymd`, `start`, `end`, `last_update`) are strings and accept
  `YYYY-MM-DD`, RFC 3339 or unix seconds. The server converts to what the
  endpoint wants. A plain date is local midnight, or 23:59:59 for an end.
- **Default windows** match the CLI: 30 days for the decoded measure tools, 7
  days for `withings_activity`, `withings_workouts`, `withings_nights` and the
  endpoint tools under them (`measure_getactivity`, `measure_getworkouts`,
  `sleep_getsummary`), 24 hours for `withings_sleep_stages` and `sleep_get`.
  `withings_intraday`, `withings_ecg` and `withings_stethoscope` send no
  window unless given one.
- **`data_fields`** is a comma-separated string. When omitted, every
  documented field is requested, because Withings otherwise returns almost
  nothing for activity, workouts and sleep.
- **Pagination**: there is no streaming over MCP (the CLI's `--all` has no
  counterpart). When a result has a truthy `more`, call again with the same
  arguments plus `offset` set to the returned `offset`.
  On the decoded measure tools, `latest: true` follows every page itself and
  returns the newest measure of each type.
- **24-hour endpoints**: `withings_sleep_stages`, `withings_intraday`,
  `withings_sleep_get` and
  `withings_measure_getintradayactivity` refuse a window longer than 24 hours
  (`window_too_large`); call once per 24-hour window.
- **`dry_run`**: every endpoint tool, read-only or mutating, takes
  `dry_run: true`, which returns the exact request (URL, action, parameters;
  secrets redacted) without sending anything and without needing credentials.
  Use it before any mutating call. The decoded and diagnostic tools do not
  declare `dry_run` and reject it like any other undeclared argument.
- **Credentials are never arguments.** `client_id`, `nonce`, `signature` and
  the bearer token are added by the server.
- **Annotations**: read-only tools carry `readOnlyHint: true`; mutating tools
  carry `readOnlyHint: false` and `destructiveHint: true`.
  `withings_auth_begin` and `withings_auth_complete` carry both `false`: they
  change nothing at Withings, only the pending login and the credentials
  stored on the server.

## Result and error shape

Every tool returns a single `text` content block.

- **Endpoint tools** return Withings' `body` as JSON text (the
  `{"status":0,"body":...}` wrapper is removed).
- **JSON text is not HTML-escaped**: `&`, `<` and `>` appear as themselves, so
  a URL in a result can be used as it is.
- **Decoded tools** return the decoded document described above.
- **A failure** returns the same envelope the CLI prints on stdout, with
  `isError: true`, so a model can read `kind` and `hint` and correct itself:

```json
{"content":[{"type":"text","text":"{\"error\":{\"kind\":\"auth\",\"code\":2,\"reason\":\"no_credentials\",\"message\":\"no Withings credentials are configured\",\"hint\":\"run 'wcli auth login', or set WITHINGS_TOKEN to an access token\"}}"}],"isError":true}
```

That is the shape without app credentials. With `WITHINGS_CLIENT_ID` and
`WITHINGS_CLIENT_SECRET` set, a `login` object rides next to `error`; see
[Offered without asking](#offered-without-asking).

`kind` and `code` mean the same as on the CLI:

| code | kind | meaning | what the model should do |
|------|------|---------|--------------------------|
| 0 | `ok` | success | continue |
| 1 | `internal` | internal error (bug) | surface to caller |
| 2 | `auth` | missing/invalid/expired credentials (Withings status 100-102, 200, 401) | run 'wcli auth login', or call `withings_auth_begin`; do not loop |
| 3 | `usage` | bad flags, values or dates, caught client-side or reported by Withings as invalid params | fix the invocation via 'wcli schema' |
| 4 | `config` | config or keyring problem | run 'wcli doctor' |
| 5 | `api` | Withings failed or refused the request for another reason (not implemented, bad state, generic error) | inspect .error.reason and .error.status |
| 6 | `network` | network failure or timeout reaching Withings (including status 522) | retry with backoff |
| 7 | `ratelimit` | rate limited (Withings status 601; 120 requests/minute per app on the free plan) | wait 60 seconds, then retry with backoff |
| 8 | `forbidden` | not entitled: missing OAuth scope, API plan, or partner contract (Withings status 214, 277, 2553, 2555) | do not retry; re-authorize with the needed scopes or tell the user |

`error.status` is Withings' own status number when the API refused the call.
Read-only calls are retried by the server on transport errors; mutating calls
never are. A usage error raised by validation looks like this:

```json
{"content":[{"type":"text","text":"{\"error\":{\"kind\":\"usage\",\"code\":3,\"reason\":\"window_too_large\",\"message\":\"sleep get: the window is 119h59m59s but the endpoint returns at most 24 hours per call\",\"hint\":\"Withings silently returns only the first 24 hours after startdate; narrow the window to at most 24 hours, and call the tool once per window\"}}"}],"isError":true}
```

## Endpoints that are never tools

A tool result is handed to the model, so a token in a result is a token in a
model's context. Six endpoints return credentials in their response and are
therefore not MCP tools under any flag combination, `--allow-write --partner`
included:

| CLI command | Returns | Audience |
|---|---|---|
| `wcli oauth2 createclient` | a client secret | partner |
| `wcli oauth2 getdemoaccess` | access and refresh tokens | public |
| `wcli oauth2 recoverauthorizationcode` | an authorization code | partner |
| `wcli oauth2 requesttoken` | access and refresh tokens | public |
| `wcli user activate` | an authorization code | partner |
| `wcli dropshipment createuserorder` | an authorization code | partner |

The rule is an attribute of the endpoint registry (`returns_secrets` in
`internal/withingsapi/data/endpoints.json`), not a list in the server, and
`TestSecretReturningEndpointsAreNeverTools` fails if a marked endpoint is
exposed or if an endpoint whose documented response holds a token, secret or
code is left unmarked. Calling one of them is the same protocol error as any
other unknown tool.

They remain CLI commands (`wcli schema` reports `"returns_secrets": true`
and no `mcp_tool` for them, and their help carries a warning). A model does
not need any of them to read data: `wcli auth login` on the command line,
or `withings_auth_begin` and `withings_auth_complete` from the chat, are the
managed ways to obtain and store tokens, and they return none.

## Example session

Raw JSON-RPC piped at `wcli mcp serve`, as a client library would send it
over stdio:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"0.0.1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"withings_weight","arguments":{"latest":true}}}
```

The `initialize` result:

```json
{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"logging":{},"tools":{"listChanged":true}},"protocolVersion":"2025-06-18","serverInfo":{"name":"withings","version":"0.4.1"}}}
```

Among the `tools/list` results, the entry for `withings_weight`:

```json
{
  "annotations": {
    "destructiveHint": false,
    "idempotentHint": false,
    "readOnlyHint": true
  },
  "description": "Weight history, decoded to kilograms.\nReads `measure getmeas` and flattens it to one record per measure:\n{time (RFC 3339), type (id), key (e.g. \"weight\"), value (raw value x 10^exponent, already applied),\nunit, grpid, deviceid, category, attrib, attrib_name? (device, device_ambiguous, manual, manual_at_creation, bpm_auto, confirmed, guided_conditions),\nambiguous (true when the device could not tell which user it measured), model, model_id?, model_name? (the product name of a documented model_id), position?, position_name? (e.g. \"left_arm\" for a body segment;\nabsent for a position code without a known name, the number is always kept), meaning?, note?, metric?:{value,unit}, feet_inches?, raw:{value,exponent}}.\nA unit of \"code\" is a classification: type 130 (atrial fibrillation from ECG) carries its meaning; type 139 (atrial fibrillation from PPG)\nhas no published value table, so its record carries a note saying the code is undocumented instead of a meaning.\nOne call returns one page: {measures:[...], count, more, offset, timezone, updatetime, window, units, warnings?}.\nwarnings is present when the page holds an ambiguous group; it lists the grpids and says how to confirm or reject them.\nWith latest it also covers an ambiguous group of the window that is older than the records returned.\nunits=imperial converts kg to lb, m to in and °C to °F (rounded to 2 decimals) and keeps the metric value in metric;\npulse wave velocity stays in m/s, the unit it is quoted in clinically.\nThe default window is the last 30 days; pass start/end or last_update to change it.\nTypes returned: weight.",
  "inputSchema": {
    "additionalProperties": false,
    "properties": {
      "category": {
        "default": "real",
        "description": "real = measurements (default), goals = the user's objectives. Values: real = measurements; goals = user objectives.",
        "enum": [
          "real",
          "goals"
        ],
        "type": "string"
      },
      "end": {
        "description": "End of the window: YYYY-MM-DD (the whole day), RFC 3339 or unix seconds. Default: now. Accepts YYYY-MM-DD, RFC 3339 or unix seconds.",
        "type": "string"
      },
      "last_update": {
        "description": "Return everything created or modified since this time instead of a start/end window (for incremental sync). Accepts YYYY-MM-DD, RFC 3339 or unix seconds.",
        "type": "string"
      },
      "latest": {
        "description": "Return only the newest measure of each type within the window (follows every page itself).",
        "type": "boolean"
      },
      "offset": {
        "description": "Resume from the offset a previous page returned when more was true.",
        "type": "integer"
      },
      "start": {
        "description": "Start of the window: YYYY-MM-DD, RFC 3339 or unix seconds. Default: 30 days before end. Accepts YYYY-MM-DD, RFC 3339 or unix seconds.",
        "type": "string"
      },
      "units": {
        "description": "Unit system of the decoded values. Default: metric. With imperial, every converted record also carries metric:{value,unit} next to raw; percentages, bpm, mmHg, m/s (pulse wave velocity) and unitless values are never converted. Values: metric = kg, m, °C as Withings sends them; imperial = lb, in (with feet_inches), °F; the metric value stays in each record.",
        "enum": [
          "metric",
          "imperial"
        ],
        "type": "string"
      }
    },
    "required": [],
    "type": "object"
  },
  "name": "withings_weight"
}
```

And the `tools/call` result. This one was produced by the real server talking
to a local fake API (`WITHINGS_API_BASE` plus `WITHINGS_TOKEN`), so **the
measurement values are illustrative**:

```json
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"measures\":[{\"time\":\"2026-11-30T13:00:00+01:00\",\"type\":1,\"key\":\"weight\",\"value\":72.345,\"unit\":\"kg\",\"grpid\":1001,\"deviceid\":\"f0e1d2c3b4a5968778695a4b3c2d1e0f\",\"category\":1,\"attrib\":0,\"attrib_name\":\"device\",\"ambiguous\":false,\"model\":\"Body+\",\"raw\":{\"value\":72345,\"exponent\":-3}}],\"count\":1,\"more\":false,\"offset\":null,\"timezone\":\"Europe/Paris\",\"updatetime\":\"2026-11-30T12:01:00Z\",\"window\":{\"end\":\"2026-12-02T19:24:41Z\",\"start\":\"2026-11-02T19:24:41Z\"},\"units\":\"metric\"}"}]}}
```

`withings_version` and `withings_auth_status` with no credentials stored:

```json
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"version\":\"0.4.1\",\"commit\":\"9b4054c\",\"date\":\"2026-12-02T15:04:27Z\",\"allow_write\":false,\"partner\":false}"}]}}
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"authenticated\":false,\"method\":null,\"userid\":null,\"backend\":\"encrypted-file\",\"scopes\":[],\"expires_at\":null,\"expired\":false,\"refreshable\":false,\"demo\":false,\"env_override\":false,\"app_credentials\":null,\"hint\":\"set WITHINGS_CLIENT_ID and WITHINGS_CLIENT_SECRET in the MCP host's settings for this server (from an app at https://developer.withings.com whose Callback URL is http://localhost:8989/callback, or WITHINGS_REDIRECT_URI), then call withings_auth_begin; or run 'wcli auth login' in a terminal\"}"}]}}
```

A `dry_run` call on a mutating tool (server started with `--allow-write`):

```json
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"dry_run\":true,\"sent\":false,\"endpoint\":\"notify subscribe\",\"mutating\":true,\"auth\":\"bearer\",\"method\":\"POST\",\"url\":\"https://wbsapi.withings.net/notify\",\"headers\":{\"Authorization\":\"Bearer <redacted>\",\"Content-Type\":\"application/x-www-form-urlencoded\",\"User-Agent\":\"withings-cli/0.4.1\"},\"params\":{\"action\":\"subscribe\",\"appli\":\"1\",\"callbackurl\":\"https://example.com/hook\"}}"}]}}
```
