# MCP server

`withings mcp serve` runs a [Model Context Protocol](https://modelcontextprotocol.io)
server on stdio, built with the official
[`modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk).
Its tools are generated from the same endpoint registry
(`internal/withingsapi/data/endpoints.json`) that generates the
`withings <service> <action>` commands and the `withings schema` manifest, so
the three cannot drift apart. The tables below were generated from
`withings schema` and a `tools/list` call against the binary
(`0.1.0`); regenerate them the same way, as shown at
[the bottom of this file](#example-session).

```sh
withings mcp serve                          # public, read-only tools
withings mcp serve --allow-write            # plus public mutating tools
withings mcp serve --partner                # plus partner read-only tools
withings mcp serve --allow-write --partner  # everything
```

The server uses the credentials stored by `withings auth login` (or
`WITHINGS_TOKEN`); log in before starting it. stdout belongs to the MCP
transport. A one-line banner goes to stderr, for example
`withings MCP server on stdio (allow-write=true, partner=true)`.

## Registering with a client

Claude Code:

```sh
claude mcp add withings -- withings mcp serve
claude mcp add withings-rw -- withings mcp serve --allow-write
```

Claude Desktop (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "withings": {
      "command": "withings",
      "args": ["mcp", "serve"]
    }
  }
}
```

Any other stdio client: command `withings`, arguments `mcp`, `serve` and the
flags you want. Use the binary's absolute path if the client does not inherit
your `PATH`. To use the encrypted-file store or a non-default config
directory, set `WITHINGS_KEYRING_BACKEND` / `WITHINGS_CONFIG_DIR` in the
client's `env` block for the server.

## What each flag combination exposes

| Flags | Tools | Contents |
|-------|-------|----------|
| (none) | 26 | 7 decoded tools, 2 diagnostic tools, 17 public read-only endpoints |
| `--allow-write` | 31 | plus 5 public mutating endpoints |
| `--partner` | 41 | plus 15 partner read-only endpoints |
| `--allow-write --partner` | 72 | plus 26 partner mutating endpoints (they need both flags) |

The default is deliberately small and safe: a session cannot change anything
at Withings unless it was started with `--allow-write`. Partner endpoints need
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

### Decoded and diagnostic tools (always present, 9)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_measures` | `withings measures` | `category`, `end`, `last_update`, `latest`, `offset`, `start`, `types` |
| `withings_weight` | `withings weight` | `category`, `end`, `last_update`, `latest`, `offset`, `start` |
| `withings_body` | `withings body` | `category`, `end`, `last_update`, `latest`, `offset`, `start` |
| `withings_bp` | `withings bp` | `category`, `end`, `last_update`, `latest`, `offset`, `start` |
| `withings_devices` | `withings devices` | none |
| `withings_goals` | `withings goals` | none |
| `withings_whoami` | `withings whoami` | none |
| `withings_auth_status` | `withings auth status` | none |
| `withings_version` | `withings version` | none |

`withings_measures`, `withings_weight`, `withings_body` and `withings_bp`
return `{measures:[...], count, more, offset, timezone, updatetime, window}`
with one record per measure and `value x 10^unit` already applied. Prefer them
to `withings_measure_getmeas`. `withings_auth_status` and `withings_whoami`
make no network call and return no secrets.

### Endpoint tools

One tool per Withings endpoint, named `withings_<service>_<action>`, grouped
by the flags that expose them.

#### Public read-only: always present (17)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_oauth2_authorize2` | `withings oauth2 authorize2` | `mode`, `redirect_uri`*, `response_type`, `scope`*, `state`* |
| `withings_oauth2_getdemoaccess` | `withings oauth2 getdemoaccess` | `scope_oauth2`* |
| `withings_signature_getnonce` | `withings signature getnonce` | none |
| `withings_measure_getmeas` | `withings measure getmeas` | `category`, `enddate`, `lastupdate`, `meastype`, `meastypes`, `offset`, `startdate` |
| `withings_measure_getactivity` | `withings measure getactivity` | `data_fields`, `enddateymd`, `lastupdate`, `offset`, `startdateymd` |
| `withings_measure_getintradayactivity` | `withings measure getintradayactivity` | `data_fields`, `enddate`, `startdate` |
| `withings_measure_getworkouts` | `withings measure getworkouts` | `data_fields`, `enddateymd`, `lastupdate`, `offset`, `startdateymd` |
| `withings_heart_get` | `withings heart get` | `signal_token`, `signalid`, `with_filtered`, `with_intervals` |
| `withings_heart_list` | `withings heart list` | `enddate`, `offset`, `startdate` |
| `withings_stetho_get` | `withings stetho get` | `signalid`* |
| `withings_stetho_list` | `withings stetho list` | `enddate`, `offset`, `startdate` |
| `withings_sleep_get` | `withings sleep get` | `data_fields`, `enddate`, `meastypes`, `startdate` |
| `withings_sleep_getsummary` | `withings sleep getsummary` | `data_fields`, `enddateymd`, `lastupdate`, `offset`, `startdateymd` |
| `withings_user_getdevice` | `withings user getdevice` | none |
| `withings_user_getgoals` | `withings user getgoals` | none |
| `withings_notify_get` | `withings notify get` | `appli`, `callbackurl`* |
| `withings_notify_list` | `withings notify list` | `appli` |

#### Public mutating: `--allow-write` (5)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_oauth2_requesttoken` | `withings oauth2 requesttoken` | `code`, `dry_run`, `grant_type`*, `redirect_uri`, `refresh_token` |
| `withings_oauth2_revoke` | `withings oauth2 revoke` | `dry_run`, `userid`* |
| `withings_notify_revoke` | `withings notify revoke` | `appli`, `callbackurl`*, `dry_run` |
| `withings_notify_subscribe` | `withings notify subscribe` | `appli`*, `callbackurl`*, `comment`, `dry_run` |
| `withings_notify_update` | `withings notify update` | `appli`*, `callbackurl`*, `comment`, `dry_run`, `new_appli`, `new_callbackurl` |

#### Partner read-only: `--partner` (15)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_oauth2_listusers` | `withings oauth2 listusers` | `offset` |
| `withings_user_get` | `withings user get` | `email`, `userid` |
| `withings_rawdata_get` | `withings rawdata get` | `enddate`*, `hash_deviceid`*, `offset`, `rawdata_type`*, `startdate`* |
| `withings_device_getfeatures` | `withings device getfeatures` | `model`*, `userid`* |
| `withings_dropshipment_getorderstatus` | `withings dropshipment getorderstatus` | `customer_ref_ids`, `customerid`, `enrich`, `order_ids` |
| `withings_order_getdetail` | `withings order getdetail` | `customer_ref_ids`, `customerid`, `order_ids` |
| `withings_survey_get` | `withings survey get` | `lang`, `surveyid`* |
| `withings_survey_list` | `withings survey list` | `offset` |
| `withings_survey_listusers` | `withings survey listusers` | `surveyid`* |
| `withings_answers_get` | `withings answers get` | `enddate`, `startdate`*, `surveyid`, `userid`* |
| `withings_nudge_get` | `withings nudge get` | `nudgeid`* |
| `withings_nudge_list` | `withings nudge list` | `offset` |
| `withings_nudgecampaign_get` | `withings nudgecampaign get` | `nudgecampaignid`* |
| `withings_nudgecampaign_list` | `withings nudgecampaign list` | `offset` |
| `withings_nudgecampaign_listusers` | `withings nudgecampaign listusers` | `nudgecampaignid`*, `offset` |

#### Partner mutating: `--allow-write --partner` (26)

| Tool | CLI twin | Arguments (`*` = required) |
|---|---|---|
| `withings_oauth2_createclient` | `withings oauth2 createclient` | `description`*, `dry_run`, `intended_environment`*, `intended_integrations`*, `name`*, `redirect_uris`* |
| `withings_oauth2_recoverauthorizationcode` | `withings oauth2 recoverauthorizationcode` | `dry_run`, `userid`* |
| `withings_measure_confirmuser` | `withings measure confirmuser` | `dry_run`, `grpid`*, `is_confirmed`* |
| `withings_user_activate` | `withings user activate` | `birthdate`*, `dry_run`, `email`*, `external_id`*, `firstname`, `gender`*, `goals`, `lastname`, `mac_addresses`*, `mailingpref`*, `measures`*, `phonenumber`, `preflang`*, `recovery_code`, `redirect_uri`, `shortname`*, `timezone`*, `unit_pref`* |
| `withings_user_addtorpm` | `withings user addtorpm` | `assistance_onboarding`, `category`, `department`, `dry_run`, `external_ids`, `icdcodeids`, `programid`*, `sms_onboarding`, `userid`* |
| `withings_user_link` | `withings user link` | `dry_run`, `mac_addresses`* |
| `withings_user_unlink` | `withings user unlink` | `dry_run`, `mac_address`* |
| `withings_rawdata_activate` | `withings rawdata activate` | `dry_run`, `enddate`, `hash_deviceid`*, `rawdata_type`* |
| `withings_rawdata_deactivate` | `withings rawdata deactivate` | `dry_run`, `hash_deviceid`*, `rawdata_type` |
| `withings_device_disablefeature` | `withings device disablefeature` | `dry_run`, `feature_name`*, `model`*, `userid`* |
| `withings_device_enablefeature` | `withings device enablefeature` | `dry_run`, `feature_name`*, `model`*, `userid`* |
| `withings_device_endpartnerprogram` | `withings device endpartnerprogram` | `dry_run`, `mac_address`*, `status`* |
| `withings_dropshipment_createorder` | `withings dropshipment createorder` | `customerid`, `dry_run`, `order`*, `platformid`, `testmode` |
| `withings_dropshipment_createuserorder` | `withings dropshipment createuserorder` | `birthdate`*, `dry_run`, `email`*, `external_id`*, `firstname`, `gender`*, `goals`, `lastname`, `mailingpref`*, `measures`*, `order`*, `phonenumber`, `preflang`*, `recovery_code`, `shortname`*, `testmode`, `timezone`*, `unit_pref`* |
| `withings_dropshipment_delete` | `withings dropshipment delete` | `dry_run`, `order_id`* |
| `withings_dropshipment_update` | `withings dropshipment update` | `dry_run`, `order`*, `order_id`* |
| `withings_survey_activate` | `withings survey activate` | `dry_run`, `surveyid`*, `userids`* |
| `withings_survey_deactivate` | `withings survey deactivate` | `dry_run`, `surveyid`*, `userids`* |
| `withings_nudge_create` | `withings nudge create` | `content`*, `dry_run`, `iconids`*, `model`*, `position` |
| `withings_nudge_delete` | `withings nudge delete` | `dry_run`, `nudgeid`* |
| `withings_nudge_update` | `withings nudge update` | `content`, `dry_run`, `iconids`, `model`, `nudgeid`*, `position` |
| `withings_nudgecampaign_addusers` | `withings nudgecampaign addusers` | `dry_run`, `nudgecampaignid`*, `userids`* |
| `withings_nudgecampaign_create` | `withings nudgecampaign create` | `dry_run`, `enddate`*, `max_display_count`*, `nudgeid`*, `startdate`* |
| `withings_nudgecampaign_delete` | `withings nudgecampaign delete` | `dry_run`, `nudgecampaignid`* |
| `withings_nudgecampaign_removeusers` | `withings nudgecampaign removeusers` | `dry_run`, `nudgecampaignid`*, `userids`* |
| `withings_nudgecampaign_update` | `withings nudgecampaign update` | `dry_run`, `enddate`, `max_display_count`, `nudgecampaignid`*, `nudgeid`, `startdate` |

## Argument conventions

- **Names** are the vendor parameter names in snake_case, which are the CLI
  flags with `-` replaced by `_` (`--data-fields` is `data_fields`,
  `--last-update` is `last_update`).
- **Schemas are strict**: every tool's input schema has
  `additionalProperties: false`, lists `required` arguments and carries enums
  where the registry has them. An unknown argument is rejected with an
  `unknown_param` usage error whose hint lists the valid names.
- **Dates** (`startdate`, `enddate`, `lastupdate`, `startdateymd`,
  `enddateymd`, `start`, `end`, `last_update`) are strings and accept
  `YYYY-MM-DD`, RFC 3339 or unix seconds. The server converts to what the
  endpoint wants. A plain date is local midnight, or 23:59:59 for an end.
- **Default windows** match the CLI: 30 days for the decoded measure tools, 7
  days for `measure_getactivity`, `measure_getworkouts` and
  `sleep_getsummary`, 24 hours for `sleep_get`.
- **`data_fields`** is a comma-separated string. When omitted, every
  documented field is sent, because Withings otherwise returns almost
  nothing.
- **Pagination**: there is no `--all`. When a result has a truthy `more`, call
  again with the same arguments plus `offset` set to the returned `offset`.
  On the decoded measure tools, `latest: true` follows every page itself and
  returns the newest measure of each type.
- **24-hour endpoints**: `withings_sleep_get` and
  `withings_measure_getintradayactivity` refuse a window longer than 24 hours
  (`window_too_large`); call once per 24-hour window.
- **`dry_run`**: every mutating tool takes `dry_run: true`, which returns the
  exact request (URL, action, parameters; secrets redacted) without sending
  anything. Use it before the real call.
- **Credentials are never arguments.** `client_id`, `nonce`, `signature` and
  the bearer token are added by the server.
- **Annotations**: read-only tools carry `readOnlyHint: true`; mutating tools
  carry `readOnlyHint: false` and `destructiveHint: true`.

## Result and error shape

Every tool returns a single `text` content block.

- **Endpoint tools** return Withings' `body` as JSON text (the
  `{"status":0,"body":...}` wrapper is removed).
- **Decoded tools** return the decoded document described above.
- **A failure** returns the same envelope the CLI prints on stdout, with
  `isError: true`, so a model can read `kind` and `hint` and correct itself:

```json
{"content":[{"type":"text","text":"{\"error\":{\"kind\":\"auth\",\"code\":2,\"reason\":\"no_credentials\",\"message\":\"no Withings credentials are configured\",\"hint\":\"run 'withings auth login', or set WITHINGS_TOKEN to an access token\"}}"}],"isError":true}
```

`kind` and `code` mean the same as on the CLI:

| code | kind | meaning | what the model should do |
|------|------|---------|--------------------------|
| 0 | `ok` | success | continue |
| 1 | `internal` | internal error (bug) | surface to caller |
| 2 | `auth` | missing/invalid/expired credentials (Withings status 100-102, 200, 401) | run 'withings auth login'; do not loop |
| 3 | `usage` | bad flags, values or dates, caught client-side or reported by Withings as invalid params | fix the invocation via 'withings schema' |
| 4 | `config` | config or keyring problem | run 'withings doctor' |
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

## Tokens in tool results

Two endpoint tools return OAuth tokens in their result, because that is what
the endpoints do: `withings_oauth2_getdemoaccess` (default set; tokens for
Withings' demo account) and `withings_oauth2_requesttoken` (`--allow-write`).
A model does not need either to read data; `withings auth login` on the
command line is the managed way to obtain and store tokens.

## Example session

Raw JSON-RPC piped at `withings mcp serve`, as a client library would send it
over stdio:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"0.0.1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"withings_weight","arguments":{"latest":true}}}
```

The `initialize` result:

```json
{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"logging":{},"tools":{"listChanged":true}},"protocolVersion":"2025-06-18","serverInfo":{"name":"withings","version":"0.1.0"}}}
```

Among the `tools/list` results, the entry for `withings_weight`:

```json
{
  "annotations": {
    "destructiveHint": false,
    "idempotentHint": false,
    "readOnlyHint": true
  },
  "description": "Weight history, decoded to kilograms.\nReads `measure getmeas` and flattens it to one record per measure:\n{time (RFC 3339), type (id), key (e.g. \"weight\"), value (raw value x 10^exponent, already applied),\nunit, grpid, deviceid, category, attrib, model, position?, meaning?, raw:{value,exponent}}.\nWithout --all the document is {measures:[...], count, more, offset, timezone, updatetime, window}.\nThe default window is the last 30 days; pass start/end or last_update to change it.\nTypes returned: weight.",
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
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"measures\":[{\"time\":\"2026-11-30T13:00:00+01:00\",\"type\":1,\"key\":\"weight\",\"value\":72.345,\"unit\":\"kg\",\"grpid\":1001,\"deviceid\":\"f0e1d2c3b4a5968778695a4b3c2d1e0f\",\"category\":1,\"attrib\":0,\"model\":\"Body+\",\"raw\":{\"value\":72345,\"exponent\":-3}}],\"count\":1,\"more\":false,\"offset\":null,\"timezone\":\"Europe/Paris\",\"updatetime\":\"2026-11-30T12:01:00Z\",\"window\":{\"end\":\"2026-12-02T04:34:24Z\",\"start\":\"2026-11-02T04:34:24Z\"}}"}]}}
```

`withings_version` and `withings_auth_status` with no credentials stored:

```json
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"version\":\"0.1.0\",\"commit\":\"70fa108\",\"date\":\"2026-12-01T00:00:00Z\",\"allow_write\":false,\"partner\":false}"}]}}
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"authenticated\":false,\"method\":null,\"userid\":null,\"backend\":\"encrypted-file\",\"scopes\":[],\"expires_at\":null,\"expired\":false,\"refreshable\":false,\"demo\":false,\"env_override\":false}"}]}}
```

A `dry_run` call on a mutating tool (server started with `--allow-write`):

```json
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"dry_run\":true,\"sent\":false,\"endpoint\":\"notify subscribe\",\"mutating\":true,\"auth\":\"bearer\",\"method\":\"POST\",\"url\":\"https://wbsapi.withings.net/notify\",\"headers\":{\"Authorization\":\"Bearer <redacted>\",\"Content-Type\":\"application/x-www-form-urlencoded\",\"User-Agent\":\"withings-cli/0.1.0\"},\"params\":{\"action\":\"subscribe\",\"appli\":\"1\",\"callbackurl\":\"https://example.com/hook\"}}"}]}}
```
