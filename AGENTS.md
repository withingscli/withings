# AGENTS.md: operating manual for driving `wcli`

You are an LLM (or an agent runtime acting for one) calling the `wcli`
CLI, or its MCP twin (`wcli mcp serve`). This is the terse contract;
`README.md` has the prose and examples.

## The contract

- **stdout is JSON, and only JSON.** Exactly one of: a single JSON document,
  an NDJSON stream ending in one `{"type":"summary",...}` line, or an error
  envelope `{"error":{...}}`. That holds for `--help` and `--version` too.
  JSON is not HTML-escaped: `&`, `<` and `>` appear as themselves, so a URL in
  the output can be used as it is.
- **stderr is for humans**: progress, warnings and a readable copy of any
  error. It is sanitized (no ANSI, bidi or zero-width characters). You never
  need it to know whether a call worked.
- **The exit code and `.error.kind` always agree.** 0 is success.
- **Secrets are not your business.** Credentials sit in the OS keyring. Do not
  ask the user for tokens and do not print them. `wcli auth status` tells
  you whether you are logged in without revealing anything. Never run a
  command whose schema entry says `"returns_secrets": true` (see
  [Mutating commands](#mutating-commands-and---dry-run)).

## Start of session

```sh
wcli schema --summary     # 1. compact index of every command (path, short, audience, mutating, stdout)
wcli schema weight        # 2. full detail for the commands you will use
wcli schema measure getactivity
wcli auth status          # 3. logged in? which scopes?
```

Do not load the full `wcli schema` (about 180 KB) unless you need all of
it, and do not scrape `--help`. A scoped entry gives each flag's `name`,
`type`, `format`, `default`, `required`, `enum`, `enum_descriptions`, plus the
command's `stdout`, `exit_codes`, `audience`, `mutating`, `deprecated`,
`returns_secrets`, `mcp_tool` (the command's own MCP tool, when it has one),
`auth`, `scopes`, `scopes_mode`, `one_of` and `endpoint` (the Withings
endpoint it calls).

In the summary, skip commands with `"audience":"partner"` unless the user has
a Withings partner contract: an ordinary app is refused by them. Skip commands
with `"returns_secrets":true` always, and prefer the replacement named in the
`short` of one with `"deprecated":true`.

## Which command

Prefer the decoded commands. They request every field, do the arithmetic,
give times as RFC 3339, put the unit in the field name, add a name beside
every numeric code and turn objects keyed by timestamp into sorted lists:

| Need | Command |
|---|---|
| weight | `wcli weight` |
| body composition (fat, muscle, bone, water, ...) | `wcli body` |
| blood pressure and pulse | `wcli bp` |
| one record per weigh-in, every reading in it | `wcli weighins` |
| any measure type(s) | `wcli measures --types weight,fat_ratio` |
| devices, battery, last sync | `wcli devices` |
| step, sleep and weight goals | `wcli goals` |
| who is logged in (no network) | `wcli whoami` |
| daily steps, distance, calories, active time | `wcli activity` |
| workouts (activity named, duration, metrics) | `wcli workouts` |
| minute-level activity, heart rate, SpO2, HRV | `wcli intraday` |
| one summary per night | `wcli nights` |
| sleep stages and overnight series | `wcli sleep-stages` |
| ECG recordings, then one waveform | `wcli ecg`, `wcli ecg-signal --signalid N` |
| stethoscope recordings, then one signal | `wcli stethoscope`, `wcli stethoscope-signal --signalid N` |
| SpO2, temperature, VO2 max, urine biomarkers, nerve scores, ... | `wcli measures --types <keys>` |

**Drop to a raw `wcli <service> <action>` command only when** you need
Withings' untouched body, a `--dry-run` of the exact request, a narrower
`--data-fields` to shrink a response, the partner signature variant of
`heart get` (`--signal-token`), or an endpoint with no decoded command:
notifications (`notify ...`), `measure confirmuser`, OAuth and the partner
services. Everything a device records has a decoded command; a test
(`TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand`)
holds that true for every reading in `docs/DEVICE-READINGS.md`.

Useful flags on `measures`/`weight`/`body`/`bp`/`weighins`: `--latest` (newest
measure of each type, or for `weighins` the newest whole weigh-in; follows
pages itself; cannot be combined with `--all`), `--start`/`--end`,
`--last-update`, `--all`, `--units imperial` (lb, in, °F, rounded to 2
decimals; the metric value stays in `metric`; also on `goals`; pulse wave
velocity stays in m/s).

A decoded record:

```json
{"time":"2026-11-30T13:00:00+01:00","type":1,"key":"weight","value":72.345,"unit":"kg","grpid":1001,"deviceid":"f0e1d2c3b4a5968778695a4b3c2d1e0f","category":1,"attrib":0,"attrib_name":"device","ambiguous":false,"model":"Body+","raw":{"value":72345,"exponent":-3}}
```

(Illustrative values; produced by the binary against a local fake server.)
Without `--all` the document is
`{measures:[...], count, more, offset, timezone, updatetime, window, units, warnings?}`.

- **Attribution.** `attrib_name` names `attrib` (`device`, `device_ambiguous`,
  `manual`, `manual_at_creation`, `bpm_auto`, `confirmed`,
  `guided_conditions`). `ambiguous: true` means the device could not tell
  which user it measured: do not report that value as the user's. A page
  holding one carries `warnings[]` with `code` `ambiguous_attribution`, the
  `grpids` and a `resolve` string naming the exact call
  (`wcli measure confirmuser --grpid <grpid> --is-confirmed=true|false`; it
  writes to Withings and is a partner operation). With `--all` the warnings
  are in the summary line.
- **Weigh-ins.** `wcli weighins` returns `{weighins:[...], ...}`, one record
  per step on the scale: `{time, deviceid, model, category, attrib,
  attrib_name, ambiguous, grpids, readings, duplicates?}`. `readings.<key>` is
  `{type, position?, position_name?, value, unit, metric?, grpid, raw}` (a
  BodyFit tags whole-body values with one position); the three `*_segments` readings
  are `{type, unit, segments:{right_arm|left_arm|left_leg|right_leg|torso|position_<code>: {...}}}`.
  Groups merge when device, second, category and attribution match; manual
  (no device) and ambiguous groups never merge. When `more` is true the last
  weigh-in of a page may continue on the next: use `--latest` or `--all`.
- **Unknown codes.** An unknown measure type is `type_<id>`; an unknown
  position keeps `position` and has no `position_name` (`position_<code>` in
  a weigh-in). Neither is dropped.
- **`--latest` and older ambiguous groups.** `--latest` reads the whole window
  and returns only the newest record(s). If an older group in that window is
  ambiguous, `warnings` still lists its `grpid` and the message says it is
  "not among the records returned": the newest record may then not be the
  latest thing the scale captured for this user.
- **Undocumented codes.** `afib_ppg_result` (type 139) has no published value
  table. Its record has `unit: "code"`, no `meaning`, and a `note` saying the
  code is undocumented. Report the number; do not read it with the type 130
  table. `vhd` on stethoscope and ECG records is likewise passed through
  unnamed.
- **Device names.** `model_name` is added from one table when the record's
  model id is documented. A model Withings has not documented (Body
  Scan 2, Body Smart, BeamO Pro) passes through with whatever `model` and
  `model_id` Withings sent and no `model_name`; never branch on recognising a
  model.

### The other decoded commands

`activity`, `workouts`, `nights`, `ecg` and `stethoscope` return one page:
`{<list>:[...], count, more, offset, window, units?}` with the list under
`activities`, `workouts`, `nights`, `recordings`. `intraday`
(`{samples:[...], count, window, units}`) and `sleep-stages`
(`{model, model_type, segments:[...], count, window}`) are not paged; they
cover at most 24 hours per call. All of them take `--start`/`--end`
(`YYYY-MM-DD`, RFC 3339 or unix seconds) and `--all`; `activity`, `workouts`
and `nights` also take `--last-update` and `--offset`.

- **Units are in the key.** `soft_seconds`, `distance_m`, `calories_kcal`,
  `hr_average_bpm`, `rmssd_ms`, `spo2_auto_percent`,
  `core_body_temperature_celsius`, `rr_breaths_per_min`, `elevation_floors`.
  `--units imperial` adds `distance_mi` (`distance_ft` on `intraday`,
  `pool_length_yd`, `..._fahrenheit`) beside the metric key, which stays.
- **Names beside codes.** `category` + `category_name` (workouts), `state` +
  `state_name` (sleep stages: awake, light, deep, rem, manual, unspecified,
  out_of_bed), `afib` + `afib_name` and `afib_details` + `afib_details_name`
  (ECG), `wearposition` / `position` + `..._name`, `attrib` + `attrib_name`,
  `brand` + `brand_name`, `model` 16/32 + `model_type` (tracker,
  sleep_monitor) on sleep records. A code without a documented name keeps its
  number and has no name field.
- **Lists, not maps.** `intraday` samples and every series inside a
  `sleep-stages` segment (`hr_bpm`, `rr_breaths_per_min`, `snoring_seconds`,
  `sdnn_1_ms`, `rmssd_ms`, `mvt_score`, ...) are lists sorted by time; each
  entry has `time` and `timestamp`. `night_events` on a night is a list of
  `{time, event, event_name, offset_seconds}`.
- **Times.** RFC 3339 in the record's own timezone where Withings gives one
  (activity, workouts, nights, stethoscope recordings); UTC for `intraday`,
  `sleep-stages`, `ecg` and the signals, whose responses carry no timezone.
- **Absent means not sent.** A field Withings left out or sent as null is
  absent. Unknown fields are kept under Withings' own name.

A workout and one sleep-stage segment:

```json
{"id":9001,"category":7,"category_name":"Swimming","date":"2025-12-01","timezone":"Europe/Paris","start":"2025-12-01T09:00:00+01:00","end":"2025-12-01T10:00:00+01:00","duration_seconds":3600,"deviceid":"w1","model":93,"model_name":"ScanWatch","attrib":7,"attrib_name":"confirmed","modified":"2025-12-01T10:06:40+01:00","calories_kcal":310.5,"intensity":50,"hr_average_bpm":120,"hr_min_bpm":80,"hr_max_bpm":160,"hr_zone_0_light_seconds":600,"hr_zone_1_moderate_seconds":1500,"hr_zone_2_intense_seconds":1200,"hr_zone_3_maximal_seconds":300,"pause_duration_seconds":120,"spo2_average_percent":96,"pool_laps":40,"strokes":900,"pool_length_m":25,"pool_length_yd":27.34}
```

```json
{"start":"2025-12-01T00:00:00Z","end":"2025-12-01T00:30:00Z","duration_seconds":1800,"state":2,"state_name":"deep","model":"Aura Sensor V2","model_id":63,"model_name":"Aura Sensor V2","hr_bpm":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":52},{"time":"2025-12-01T00:10:00Z","timestamp":1764547800,"value":51},{"time":"2025-12-01T00:20:00Z","timestamp":1764548400,"value":50}],"rr_breaths_per_min":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":13}],"snoring_seconds":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":0}],"mvt_score":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":4}]}
```

(Illustrative values; produced by the binary against a local fake server.)

## Reacting to failure

Every non-zero exit prints exactly one JSON object on stdout:

```json
{"error":{"kind":"auth","code":2,"reason":"no_credentials","message":"no Withings credentials are configured","hint":"run 'wcli auth login', or set WITHINGS_TOKEN to an access token"}}
```

`status` is present when Withings itself refused the call (its status
number). Read `.error.hint` before improvising: it names the next command or
the valid values.

| code | kind | what happened | what you should do |
|------|------|---------------|--------------------|
| 0 | `ok` | success | proceed |
| 1 | `internal` | a bug in the CLI | report it verbatim; do not retry blindly |
| 2 | `auth` | missing, invalid or expired credentials (Withings status 100-102, 200, 401) | ask the user to run `wcli auth login`; **do not loop**. The CLI already tried one refresh |
| 3 | `usage` | a bad flag, value or date, caught client-side or reported by Withings as invalid params | fix the invocation; the hint lists valid values; check `wcli schema <command>` |
| 4 | `config` | config directory or keyring problem | run `wcli doctor` and act on its hints |
| 5 | `api` | Withings failed or refused for another reason (not implemented, bad state, generic error) | inspect `.error.reason` and `.error.status`; usually not fixed by retrying unchanged |
| 6 | `network` | timeout, DNS or connection failure, Withings status 522, or the command was interrupted (Ctrl-C/SIGTERM: reason `canceled`) | retry with backoff; consider `--timeout`. Do not retry a `canceled` one unprompted |
| 7 | `ratelimit` | Withings status 601; 120 requests/minute per application on the free plan | wait 60 seconds, then retry with backoff. There is no `Retry-After` |
| 8 | `forbidden` | missing OAuth scope, API plan or partner contract (Withings status 214, 277, 2553, 2555) | do not retry; tell the user. A missing scope needs a new login: give them the `wcli auth login --scopes ...` command from the hint verbatim. It lists the scopes already granted plus the missing one, because `--scopes` replaces the grant |

Reasons you will meet most:

| reason | kind | meaning |
|---|---|---|
| `no_credentials` | auth | nothing stored and no `WITHINGS_TOKEN` |
| `no_client_credentials` | auth | a signed endpoint needs the app's client ID and secret and none are configured |
| `no_client_id` | auth | `oauth2 authorize2` needs the app's client ID (`WITHINGS_CLIENT_ID` or a stored login) and none is configured |
| `invalid_token` | auth | Withings rejected the access token |
| `missing_app_credentials` | config | `auth begin`/`auth complete` need `WITHINGS_CLIENT_ID` and `WITHINGS_CLIENT_SECRET` (both) or stored app credentials |
| `code_exchange_failed` | auth | Withings refused the authorization code: older than 30 seconds, already used, or wrong secret or Callback URL; start the login over |
| `bad_invocation` | usage | unknown command or flag |
| `bad_timeout` | usage | `--timeout` is negative (0 disables the timeout) |
| `bad_date` | usage | a date is not `YYYY-MM-DD`, RFC 3339 or unix seconds |
| `invalid_value` | usage | a value is outside the flag's enum; the hint lists valid values |
| `unknown_measure_type` | usage | `--types` has an unknown key; the hint lists them |
| `missing_required`, `missing_one_of` | usage | a required flag, or one of a group, is missing |
| `conflicting_params` | usage | flags that exclude each other; the message names both (`--startdateymd and --lastupdate are mutually exclusive`) |
| `window_too_large` | usage | more than 24 hours asked from a 24-hour endpoint |
| `invalid_params` | usage | Withings rejected the parameters |
| `rate_limited` | ratelimit | status 601 |
| `not_entitled` | forbidden | scope, plan or partner contract missing |
| `not_implemented`, `bad_state`, `upstream_error` | api | Withings status 2554, 524, anything else |
| `request_failed`, `timeout`, `upstream_timeout` | network | could not reach Withings; no answer within `--timeout`; Withings timed out |
| `canceled` | network | the command was interrupted by a signal |
| `bad_endpoint_override` | config | `WITHINGS_API_BASE` or `WITHINGS_AUTHORIZE_URL` is not https (http is accepted for localhost only) |

Unknown commands and flags come back in the same envelope (exit 3), so you
never parse cobra's own error text. `--help`, `-h` and `wcli help
[command]` print the help text on stderr and a small JSON pointer on stdout
(`{"command","short","usage","subcommands"?,"schema"}`, where `schema` is the
`wcli schema ...` call for the same command); use that schema call
instead. `--version` prints the same JSON as `wcli version`.
`wcli doctor` always exits 0: read its `"ok"` field and per-check hints.

## Dates: read this before querying

- **Every date flag accepts `YYYY-MM-DD`, RFC 3339 or unix seconds.** Withings
  wants epoch seconds on some endpoints (`startdate`, `enddate`, `lastupdate`)
  and `YYYY-MM-DD` on others (`startdateymd`, `enddateymd`). The CLI converts,
  so pass whichever form you have. Responses are not converted on raw
  commands: `date`, `created`, `modified`, `startdate` come back as epoch
  seconds, and `date` on activity and sleep summaries as `YYYY-MM-DD`.
- A plain date is local midnight as a start and 23:59:59 as an end. One whole
  day D is `--startdate D --enddate D` (or `--start D --end D`).
- **Default windows** when you pass no dates: 30 days for
  `measures`/`weight`/`body`/`bp`/`weighins`; 7 days for `activity`,
  `workouts`, `nights` (and raw `measure getactivity`, `measure getworkouts`,
  `sleep getsummary`); 24 hours for `sleep-stages` (and `sleep get`).
  `intraday`, `ecg`, `stethoscope` (and raw `measure getmeas`, `heart list`,
  `stetho list`, `measure getintradayactivity`) send no window unless you
  give one.
- **A window or `lastupdate`, never both.** `--lastupdate` (`--last-update` on
  decoded commands) means "everything created or modified since". Use it for
  incremental sync: remember the largest `modified` you have seen and pass it
  next time.
- **24-hour limit.** `sleep-stages`, `intraday` and the raw `sleep get` and
  `measure getintradayactivity` return at
  most 24 hours per call; Withings silently drops the rest. The CLI refuses a
  longer window with `window_too_large`. Either narrow the window or pass
  `--all`, which fetches the whole window in 24-hour chunks.

## Gotchas specific to Withings

- **`value x 10^unit`.** Raw `measure getmeas` returns integers with an
  exponent: `{"value":72345,"type":1,"unit":-3}` is 72.345 kg. Use
  `measures`/`weight`/`body`/`bp` instead, which apply it with exact decimal
  arithmetic and name the type (`key`) and unit. Only use raw `getmeas` when
  you need the untouched groups.
- **`data_fields`.** Activity, workout and sleep metrics are returned only
  when asked for. If you omit `--data-fields` the CLI sends every documented
  field. Pass it to shrink a response. Names are validated client-side.
- **Empty is not an error.** A measure type that needs Withings' Advanced
  Biomarkers plan (ECG intervals, AFib, pulse wave velocity, vascular age,
  VO2 max, skin temperature, visceral fat, segmental composition, nerve
  scores, basal metabolic rate, ...) is simply absent on the free plan. Do not
  tell the user their device did not measure it; say it may be plan-gated.
- **`more` is 0/1 on `measure getmeas` and a boolean elsewhere.** Test
  truthiness.
- **Raw `getintradayactivity` returns `series` as an object keyed by epoch
  string**, not an array, and raw `sleep get` does the same for every series
  inside a segment. `wcli intraday` and `wcli sleep-stages` return sorted
  lists instead; use them.
- **Raw field names differ between endpoints**: `modelid` in activity,
  `model_id` elsewhere; `sdnn1` in intraday activity, `sdnn_1` in `sleep get`.
  The decoded commands always say `model_id`.
- **AFib and ECG values are classification codes**, not physical quantities.
  Do not interpret them medically; report the value and the `meaning` the CLI
  attaches when it has one.
- **No profile endpoint.** An ordinary app cannot read the user's name, email
  or birthdate. `whoami` gives the user id and scopes only.
- **`user.sleepevents` is not in the default scopes.** It is only needed for
  bed-in/bed-out notifications.
- **Do not poll.** 120 requests per minute for the whole application; prefer
  one `--lastupdate` call to repeated window scans.

## Pagination pattern

Paged responses carry `more` and `offset`.

1. **Manual** (CLI or MCP): if `more` is truthy, repeat the identical call
   plus `--offset <offset>` (`offset` over MCP). Stop when `more` is falsy.
2. **`--all`** (CLI only, on commands whose schema `stdout` is
   `json|ndjson(--all)`): the CLI follows every page and streams one record
   per line, then one summary line:

   ```json
   {"command":"bp","count":3,"ok":true,"requests":2,"type":"summary"}
   ```

   `requests` is the number of API calls made, including one that failed.

   If a later page fails you still get exactly one summary line, with
   `"ok":false` and an embedded `"error"`, and the error's exit code. **Check
   `ok` before trusting `count`.** An interrupt (Ctrl-C, SIGTERM) is handled
   the same way: the stream ends with its summary line carrying a
   `network`/`canceled` error, and the exit code is 6. A stream with no
   summary line was cut off. A failure before the first page prints the
   ordinary error envelope.

`sleep-stages`, `intraday`, `sleep get` and `measure getintradayactivity` are
not paged; `--all` there walks the window in 24-hour chunks.

## Mutating commands and `--dry-run`

Commands with `"mutating": true` in the schema (`[mutating]` in their help)
change state at Withings: `notify subscribe`, `notify update`,
`notify revoke`, `oauth2 revoke`, `oauth2 requesttoken`, and most partner
endpoints. `auth login`, `auth complete`, `auth refresh` and `auth logout`
change the stored credentials (`auth logout` also deletes the credential file
and its key).

- **Run `--dry-run` first** and show the user the request. It validates the
  flags, prints the exact request with secrets redacted, sends nothing and
  needs no credentials:

  ```sh
  wcli notify subscribe --callbackurl https://example.com/hook --appli 1 --dry-run
  ```

  ```json
  {"dry_run":true,"sent":false,"endpoint":"notify subscribe","mutating":true,"auth":"bearer","method":"POST","url":"https://wbsapi.withings.net/notify","headers":{"Authorization":"Bearer <redacted>","Content-Type":"application/x-www-form-urlencoded","User-Agent":"withings-cli/0.3.3"},"params":{"action":"subscribe","appli":"1","callbackurl":"https://example.com/hook"}}
  ```

- Only send a mutating command when the user asked for that change.
- Mutating calls are never retried by the CLI. After a network error, check
  the state (`wcli notify list`) before sending again.
- `--dry-run` exists on every raw `<service> <action>` command, not on the
  decoded ones (they are read-only).
- `wcli auth logout` revokes the grant at Withings and removes that
  user's notification subscriptions. Do not run it unprompted.
- **Six raw commands print credentials on stdout** and are marked
  `"returns_secrets": true` in the schema and `[prints secrets]` in their
  help: `oauth2 requesttoken` and `oauth2 getdemoaccess` (access and refresh
  tokens), `oauth2 createclient` (a client secret), and
  `oauth2 recoverauthorizationcode`, `user activate` and
  `dropshipment createuserorder` (an authorization code). Do not run them:
  their output would land in your context. `wcli auth login` is the
  managed path and prints no token. `--dry-run` on them is safe. They have no
  MCP tool.

## Logging in

Login needs a human with a browser and the client ID and secret of their own
app from <https://developer.withings.com>. If you cannot open a browser for
them, use the two-step flow:

```sh
wcli auth login --print-url     # needs WITHINGS_CLIENT_ID; prints {"authorize_url": ...}
```

Have the user open `authorize_url`, approve, and give you the URL their
browser was redirected to. The code in it is valid for **30 seconds**, so
immediately run:

```sh
wcli auth login --code '<the full redirected URL>'   # needs WITHINGS_CLIENT_SECRET
```

Pass the whole URL, not the bare code, so `state` is verified.

On a host with no browser (SSH, a container, a NAS) where
`WITHINGS_CLIENT_ID` and `WITHINGS_CLIENT_SECRET` are already in the
environment, use begin and complete instead; neither takes app credentials
as flags:

```sh
wcli auth begin                  # prints {authorize_url, redirect_uri, expires_at, instructions}
```

Relay `authorize_url` and `instructions` to the user. They approve on any
device and give you the address the browser lands on (the page fails to load;
that is expected). Within **30 seconds** of their approval run:

```sh
wcli auth complete '<the full address>'    # or: ... | wcli auth complete -
```

The link stays valid for an hour, but each code dies 30 seconds after the
redirect and works once. On `code_exchange_failed` or
`authorization_expired`, run `wcli auth begin` again and give the user the
new link. **Never ask the user for the client secret**: it must come from the
environment, not from the conversation.

## MCP alternative

`wcli mcp serve` exposes the same operations as tools:
`withings_<service>_<action>` for raw endpoints (`withings_measure_getactivity`)
and `withings_weight`, `withings_body`, `withings_bp`, `withings_weighins`, `withings_measures`,
`withings_devices`, `withings_goals`, `withings_whoami`, `withings_activity`,
`withings_intraday`, `withings_workouts`, `withings_nights`,
`withings_sleep_stages`, `withings_ecg`, `withings_ecg_signal`,
`withings_stethoscope`, `withings_stethoscope_signal` for the decoded ones,
plus `withings_auth_status`, `withings_auth_begin`, `withings_auth_complete`
and `withings_version`. Prefer the decoded tools there too.

- Arguments are the CLI flags in snake_case (`data_fields`, `last_update`,
  `startdateymd`); dates take the same three formats.
- A failure is the same error envelope as text content with `isError` set:
  same kinds, same reactions as the table above.
- **No `--all`:** each call returns one page; page with `offset`. For the
  24-hour endpoints call once per 24-hour window.
- **Logging in from the chat.** If a data tool fails with `no_credentials`,
  `refresh_token_rejected` or `token_expired` and its result carries a
  `login` object, show the user `login.authorize_url` and relay
  `login.instructions`; then call `withings_auth_complete` with the address
  they paste back as `redirect_url`, within 30 seconds of their approval, and
  retry. Calling `withings_auth_begin` yourself gives the same link and
  instructions. Never ask for the client secret; no tool accepts it. Without
  a `login` object, the server has no app credentials: tell the user to set
  `WITHINGS_CLIENT_ID` and `WITHINGS_CLIENT_SECRET` in the MCP host's
  settings, or to run `wcli auth login` in a terminal.
- By default only public read-only tools and the login tools exist (37).
  Mutating tools appear only if the server was started with `--allow-write`
  (41), partner tools only with `--partner` (52); both flags give 78. Calling a tool that is not
  exposed is a protocol error ("unknown tool"), not an envelope.
  `withings_version` reports which classes the session exposes.
- **The six secret-returning endpoints above are never tools**, whatever the
  flags, so a token cannot arrive in a tool result.
- Every `withings_<service>_<action>` tool takes `dry_run: true` and then
  returns the request without sending it. The decoded and diagnostic tools
  take no `dry_run`. Schemas are strict: an argument a tool does not declare
  is an `unknown_param` usage error whose hint lists the valid ones.
- There is no schema tool: each tool's description and input schema carry the
  same text as `wcli schema`.

See `docs/MCP.md` for the full tool list.

## Environment

`WITHINGS_TOKEN` (an access token used as given, never refreshed),
`WITHINGS_CLIENT_ID` / `WITHINGS_CLIENT_SECRET` (the app's credentials, for
login, `auth begin`/`auth complete` and signed endpoints),
`WITHINGS_REDIRECT_URI` (the Callback URL for `auth begin`/`auth complete`,
default `http://localhost:8989/callback`), `WITHINGS_CONFIG_DIR` (same as `--config`) and
`WITHINGS_KEYRING_BACKEND=file`. `WITHINGS_API_BASE` and
`WITHINGS_AUTHORIZE_URL` are endpoint overrides for testing against a local
fake server: they must be `https://` (plain `http://` only for localhost),
otherwise every command fails with a `config` error (exit 4). Do not set them
when talking to the real Withings. `wcli schema --summary` lists them all
under `env`.
