# Withings API coverage

Audited 2026-12-24 against the Withings OpenAPI 3.0.3 document
(<https://developer.withings.com/openapi.yaml>, `info.version` "2.0",
last modified 2026-12-10, retrieved 2026-12-24) and the Withings developer guide. The unmodified spec is
checked in at `internal/withingsapi/testdata/withings-openapi.yaml`; the
curated registry built from it is `internal/withingsapi/data/endpoints.json`.
[API-ENDPOINTS.md](API-ENDPOINTS.md) is the full reference with sources.

The tables in this file were generated from `wcli schema` and an MCP
`tools/list` call against the binary (`0.4.1`), not
typed by hand.

## Summary

The CLI implements **all 63 vendor operations**: the 62 RPC actions plus the
browser authorization URL. Each one is a `wcli <service> <action>`
command. 57 of them are also a `withings_<service>_<action>` MCP tool; the
other 6 return tokens, a client secret or an authorization code and are
deliberately never MCP tools (the "No MCP tool" column).

| Service | Endpoints | Public read | Public mutating | Partner read | Partner mutating | No MCP tool |
|---|---|---|---|---|---|---|
| `oauth2` | 7 | 2 | 2 | 1 | 2 | 4 |
| `signature` | 1 | 1 | 0 | 0 | 0 | 0 |
| `measure` | 5 | 4 | 0 | 0 | 1 | 0 |
| `heart` | 2 | 2 | 0 | 0 | 0 | 0 |
| `stetho` | 2 | 2 | 0 | 0 | 0 | 0 |
| `sleep` | 2 | 2 | 0 | 0 | 0 | 0 |
| `user` | 7 | 2 | 0 | 1 | 4 | 1 |
| `notify` | 5 | 2 | 3 | 0 | 0 | 0 |
| `rawdata` | 3 | 0 | 0 | 1 | 2 | 0 |
| `device` | 4 | 0 | 0 | 1 | 3 | 0 |
| `dropshipment` | 5 | 0 | 0 | 1 | 4 | 1 |
| `order` | 1 | 0 | 0 | 1 | 0 | 0 |
| `survey` | 5 | 0 | 0 | 3 | 2 | 0 |
| `answers` | 1 | 0 | 0 | 1 | 0 | 0 |
| `nudge` | 5 | 0 | 0 | 2 | 3 | 0 |
| `nudgecampaign` | 8 | 0 | 0 | 3 | 5 | 0 |
| **total** | **63** | **17** | **5** | **15** | **26** | **6** |

- **Audience.** "public" endpoints work with any app created in the
  self-serve developer dashboard. "partner" endpoints need a Withings
  contract (partner/enterprise plan, RPM, cellular devices, research); an
  ordinary app is refused.
- **Mutating** endpoints change state at Withings. They are sent once and
  never retried. Every endpoint, mutating or not, takes `--dry-run` (CLI) or
  `dry_run` (MCP), which shows the request without sending it.
- **No MCP tool / "none: returns secrets".** The response of these endpoints
  contains access and refresh tokens (`oauth2 requesttoken`,
  `oauth2 getdemoaccess`), a client secret (`oauth2 createclient`) or an
  authorization code (`oauth2 recoverauthorizationcode`, `user activate`,
  `dropshipment createuserorder`). A tool result goes into a model's context,
  so `wcli mcp serve` never exposes them, under any flags. The registry
  marks them `returns_secrets`; `wcli schema` shows
  `"returns_secrets": true` and their help carries a warning. They remain
  available as CLI commands.
- **Served with** is the `wcli mcp serve` flag set that exposes the tool:
  none for public read-only tools, `--allow-write` for mutating ones,
  `--partner` for partner ones, both for partner mutating ones, "never" for
  the six above. On the CLI every command is always available.
- **Auth.** "bearer" is the user's access token. "signed" is a nonce plus an
  HMAC made with the application's client ID and secret, with no user token.
  "none" is the authorization URL, which the CLI only builds.
- **Paging.** `more`/`offset` endpoints accept `--offset` and `--all`.

## Endpoints

| # | Vendor operation | Service | Action | CLI command | MCP tool | Served with | Audience | Mutating | Auth | Scopes | Paging |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | Authorization URL | `oauth2` | `authorize2` | `wcli oauth2 authorize2` | `withings_oauth2_authorize2` | default | public | no | none | - | - |
| 2 | OAuth 2.0 - Create OAuth2.0 application | `oauth2` | `createclient` | `wcli oauth2 createclient` | none: returns secrets | never | partner | yes | signed | - | - |
| 3 | OAuth 2.0 - Get access to demo account | `oauth2` | `getdemoaccess` | `wcli oauth2 getdemoaccess` | none: returns secrets | never | public | no | signed | - | - |
| 4 | OAuth 2.0 - Get user list | `oauth2` | `listusers` | `wcli oauth2 listusers` | `withings_oauth2_listusers` | `--partner` | partner | no | signed | - | `more`/`offset` |
| 5 | OAuth 2.0 - Retrieve a new authorization code | `oauth2` | `recoverauthorizationcode` | `wcli oauth2 recoverauthorizationcode` | none: returns secrets | never | partner | yes | signed | - | - |
| 6 | OAuth 2.0 - Request Access and Refresh Tokens | `oauth2` | `requesttoken` | `wcli oauth2 requesttoken` | none: returns secrets | never | public | yes | signed | - | - |
| 7 | OAuth 2.0 - Revoke user access | `oauth2` | `revoke` | `wcli oauth2 revoke` | `withings_oauth2_revoke` | `--allow-write` | public | yes | signed | - | - |
| 8 | Signature v2 - Getnonce | `signature` | `getnonce` | `wcli signature getnonce` | `withings_signature_getnonce` | default | public | no | signed | - | - |
| 9 | Measure - Getmeas | `measure` | `getmeas` | `wcli measure getmeas` | `withings_measure_getmeas` | default | public | no | bearer | user.metrics | `more`/`offset` |
| 10 | Measure v2 - Confirmuser | `measure` | `confirmuser` | `wcli measure confirmuser` | `withings_measure_confirmuser` | `--allow-write` + `--partner` | partner | yes | bearer | user.metrics | - |
| 11 | Measure v2 - Getactivity | `measure` | `getactivity` | `wcli measure getactivity` | `withings_measure_getactivity` | default | public | no | bearer | user.activity | `more`/`offset` |
| 12 | Measure v2 - Getintradayactivity | `measure` | `getintradayactivity` | `wcli measure getintradayactivity` | `withings_measure_getintradayactivity` | default | public | no | bearer | user.activity | - |
| 13 | Measure v2 - Getworkouts | `measure` | `getworkouts` | `wcli measure getworkouts` | `withings_measure_getworkouts` | default | public | no | bearer | user.activity | `more`/`offset` |
| 14 | Heart v2 - Get | `heart` | `get` | `wcli heart get` | `withings_heart_get` | default | public | no | bearer | user.metrics | - |
| 15 | Heart v2 - List | `heart` | `list` | `wcli heart list` | `withings_heart_list` | default | public | no | bearer | user.metrics | `more`/`offset` |
| 16 | Stetho v2 - Get | `stetho` | `get` | `wcli stetho get` | `withings_stetho_get` | default | public | no | bearer | user.metrics | - |
| 17 | Stetho v2 - List | `stetho` | `list` | `wcli stetho list` | `withings_stetho_list` | default | public | no | bearer | user.metrics | `more`/`offset` |
| 18 | Sleep v2 - Get | `sleep` | `get` | `wcli sleep get` | `withings_sleep_get` | default | public | no | bearer | user.activity | - |
| 19 | Sleep v2 - Getsummary | `sleep` | `getsummary` | `wcli sleep getsummary` | `withings_sleep_getsummary` | default | public | no | bearer | user.activity | `more`/`offset` |
| 20 | User v2 - Activate | `user` | `activate` | `wcli user activate` | none: returns secrets | never | partner | yes | signed | - | - |
| 21 | User v2 - Addtorpm | `user` | `addtorpm` | `wcli user addtorpm` | `withings_user_addtorpm` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 22 | User v2 - Get | `user` | `get` | `wcli user get` | `withings_user_get` | `--partner` | partner | no | signed | - | - |
| 23 | User v2 - Getdevice | `user` | `getdevice` | `wcli user getdevice` | `withings_user_getdevice` | default | public | no | bearer | user.info | - |
| 24 | User v2 - Getgoals | `user` | `getgoals` | `wcli user getgoals` | `withings_user_getgoals` | default | public | no | bearer | user.metrics, user.info (any) | - |
| 25 | User v2 - Link | `user` | `link` | `wcli user link` | `withings_user_link` | `--allow-write` + `--partner` | partner | yes | bearer | user.info | - |
| 26 | User v2 - Unlink | `user` | `unlink` | `wcli user unlink` | `withings_user_unlink` | `--allow-write` + `--partner` | partner | yes | bearer | user.info | - |
| 27 | Notify - Get | `notify` | `get` | `wcli notify get` | `withings_notify_get` | default | public | no | bearer | user.activity, user.metrics (any) | - |
| 28 | Notify - List | `notify` | `list` | `wcli notify list` | `withings_notify_list` | default | public | no | bearer | user.activity, user.metrics, user.info, user.sleepevents (any) | - |
| 29 | Notify - Revoke | `notify` | `revoke` | `wcli notify revoke` | `withings_notify_revoke` | `--allow-write` | public | yes | bearer | user.activity, user.metrics (any) | - |
| 30 | Notify - Subscribe | `notify` | `subscribe` | `wcli notify subscribe` | `withings_notify_subscribe` | `--allow-write` | public | yes | bearer | user.activity, user.metrics, user.info, user.sleepevents (any) | - |
| 31 | Notify - Update | `notify` | `update` | `wcli notify update` | `withings_notify_update` | `--allow-write` | public | yes | bearer | user.activity, user.metrics (any) | - |
| 32 | Rawdata v2 - Activate | `rawdata` | `activate` | `wcli rawdata activate` | `withings_rawdata_activate` | `--allow-write` + `--partner` | partner | yes | bearer | - | - |
| 33 | Rawdata v2 - Deactivate | `rawdata` | `deactivate` | `wcli rawdata deactivate` | `withings_rawdata_deactivate` | `--allow-write` + `--partner` | partner | yes | bearer | - | - |
| 34 | Rawdata v2 - Get | `rawdata` | `get` | `wcli rawdata get` | `withings_rawdata_get` | `--partner` | partner | no | bearer | - | `more`/`offset` |
| 35 | Device v2 - Disablefeature | `device` | `disablefeature` | `wcli device disablefeature` | `withings_device_disablefeature` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 36 | Device v2 - Enablefeature | `device` | `enablefeature` | `wcli device enablefeature` | `withings_device_enablefeature` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 37 | Device v2 - Endpartnerprogram | `device` | `endpartnerprogram` | `wcli device endpartnerprogram` | `withings_device_endpartnerprogram` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 38 | Device v2 - Getfeatures | `device` | `getfeatures` | `wcli device getfeatures` | `withings_device_getfeatures` | `--partner` | partner | no | signed | - | - |
| 39 | Dropshipment v2 - Createorder | `dropshipment` | `createorder` | `wcli dropshipment createorder` | `withings_dropshipment_createorder` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 40 | Dropshipment v2 - Createuserorder | `dropshipment` | `createuserorder` | `wcli dropshipment createuserorder` | none: returns secrets | never | partner | yes | signed | - | - |
| 41 | Dropshipment v2 - Delete | `dropshipment` | `delete` | `wcli dropshipment delete` | `withings_dropshipment_delete` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 42 | Dropshipment v2 - Getorderstatus (deprecated) | `dropshipment` | `getorderstatus` | `wcli dropshipment getorderstatus` | `withings_dropshipment_getorderstatus` | `--partner` | partner | no | signed | - | - |
| 43 | Dropshipment v2 - Update | `dropshipment` | `update` | `wcli dropshipment update` | `withings_dropshipment_update` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 44 | Order v2 - Getdetail | `order` | `getdetail` | `wcli order getdetail` | `withings_order_getdetail` | `--partner` | partner | no | signed | - | - |
| 45 | Survey v2 - Activate | `survey` | `activate` | `wcli survey activate` | `withings_survey_activate` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 46 | Survey v2 - Deactivate | `survey` | `deactivate` | `wcli survey deactivate` | `withings_survey_deactivate` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 47 | Survey v2 - Get | `survey` | `get` | `wcli survey get` | `withings_survey_get` | `--partner` | partner | no | signed | - | - |
| 48 | Survey v2 - List | `survey` | `list` | `wcli survey list` | `withings_survey_list` | `--partner` | partner | no | signed | - | `more`/`offset` |
| 49 | Survey v2 - Listusers | `survey` | `listusers` | `wcli survey listusers` | `withings_survey_listusers` | `--partner` | partner | no | signed | - | - |
| 50 | Answers v2 - Get | `answers` | `get` | `wcli answers get` | `withings_answers_get` | `--partner` | partner | no | signed | - | - |
| 51 | Nudge v2 - Create | `nudge` | `create` | `wcli nudge create` | `withings_nudge_create` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 52 | Nudge v2 - Delete | `nudge` | `delete` | `wcli nudge delete` | `withings_nudge_delete` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 53 | Nudge v2 - Get | `nudge` | `get` | `wcli nudge get` | `withings_nudge_get` | `--partner` | partner | no | signed | - | - |
| 54 | Nudge v2 - List | `nudge` | `list` | `wcli nudge list` | `withings_nudge_list` | `--partner` | partner | no | signed | - | `more`/`offset` |
| 55 | Nudge v2 - Update | `nudge` | `update` | `wcli nudge update` | `withings_nudge_update` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 56 | Nudgecampaign v2 - Addusers | `nudgecampaign` | `addusers` | `wcli nudgecampaign addusers` | `withings_nudgecampaign_addusers` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 57 | Nudgecampaign v2 - Create | `nudgecampaign` | `create` | `wcli nudgecampaign create` | `withings_nudgecampaign_create` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 58 | Nudgecampaign v2 - Delete | `nudgecampaign` | `delete` | `wcli nudgecampaign delete` | `withings_nudgecampaign_delete` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 59 | Nudgecampaign v2 - Get | `nudgecampaign` | `get` | `wcli nudgecampaign get` | `withings_nudgecampaign_get` | `--partner` | partner | no | signed | - | - |
| 60 | Nudgecampaign v2 - List | `nudgecampaign` | `list` | `wcli nudgecampaign list` | `withings_nudgecampaign_list` | `--partner` | partner | no | signed | - | `more`/`offset` |
| 61 | Nudgecampaign v2 - Listusers | `nudgecampaign` | `listusers` | `wcli nudgecampaign listusers` | `withings_nudgecampaign_listusers` | `--partner` | partner | no | signed | - | `more`/`offset` |
| 62 | Nudgecampaign v2 - Removeusers | `nudgecampaign` | `removeusers` | `wcli nudgecampaign removeusers` | `withings_nudgecampaign_removeusers` | `--allow-write` + `--partner` | partner | yes | signed | - | - |
| 63 | Nudgecampaign v2 - Update | `nudgecampaign` | `update` | `wcli nudgecampaign update` | `withings_nudgecampaign_update` | `--allow-write` + `--partner` | partner | yes | signed | - | - |

`dropshipment getorderstatus` is deprecated by Withings in favour of
`order getdetail`; `wcli schema` reports it with `"deprecated": true`.

## Decoded commands

Seventeen commands sit on top of the endpoints and decode their results. They
are not vendor operations; they are listed here so the mapping is complete.
Every personal read has one: measures, activity, workouts, sleep, ECG and
stethoscope. [DEVICE-READINGS.md](DEVICE-READINGS.md) lists what each device
records, and `TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand`
fails if a reading in it cannot be reached, or comes back unnamed, through
one of these commands.

| CLI command | MCP tool | Reads | Scopes | What it adds |
|---|---|---|---|---|
| `wcli activity` | `withings_activity` | `measure getactivity` | user.activity | Daily activity totals (steps, distance, calories, active time, heart rate), one record per day, decoded. |
| `wcli body` | `withings_body` | `measure getmeas` | user.metrics | Body composition from the scale (weight, fat, muscle, bone, water, ...), decoded. |
| `wcli bp` | `withings_bp` | `measure getmeas` | user.metrics | Blood pressure (systolic, diastolic) and pulse, decoded. |
| `wcli devices` | `withings_devices` | `user getdevice` | user.info | The user's devices (model, type, battery, last sync). |
| `wcli ecg` | `withings_ecg` | `heart list` | user.metrics | ECG recordings with the atrial fibrillation result named, heart rate and blood pressure, decoded. |
| `wcli ecg-signal` | `withings_ecg_signal` | `heart get` | user.metrics | One ECG waveform with its sampling rate, duration, wear position and device named. |
| `wcli goals` | `withings_goals` | `user getgoals` | user.metrics, user.info | The user's goals: daily steps, sleep duration, target weight (decoded to kg). |
| `wcli intraday` | `withings_intraday` | `measure getintradayactivity` | user.activity | Intraday activity samples (steps, heart rate, SpO2, HRV, ...) as a time-ordered list, decoded. |
| `wcli measures` | `withings_measures` | `measure getmeas` | user.metrics | Measures decoded to one record per value (weight, body composition, blood pressure, ...). |
| `wcli nights` | `withings_nights` | `sleep getsummary` | user.activity | Sleep summaries, one record per night (durations, score, heart and breathing rates, events), decoded. |
| `wcli sleep-stages` | `withings_sleep_stages` | `sleep get` | user.activity | Sleep detail: the stages of a night in order, each with its heart rate, breathing and movement samples as lists. |
| `wcli stethoscope` | `withings_stethoscope` | `stetho list` | user.metrics | Stethoscope recordings (BeamO, BPM Core), each with its time and signal id, decoded. |
| `wcli stethoscope-signal` | `withings_stethoscope_signal` | `stetho get` | user.metrics | One stethoscope recording: the audio samples, their encoding and rate, the chest position and device named. |
| `wcli weighins` | `withings_weighins` | `measure getmeas` | user.metrics | Scale weigh-ins, one record per step on the scale with every reading it produced, decoded. |
| `wcli weight` | `withings_weight` | `measure getmeas` | user.metrics | Weight history, decoded to kilograms. |
| `wcli whoami` | `withings_whoami` | stored credentials only | - | Who the stored credentials belong to (user id, scopes, demo flag). No network call. |
| `wcli workouts` | `withings_workouts` | `measure getworkouts` | user.activity | Workouts with the activity named, start, end, duration and every metric, decoded. |

`wcli auth login|begin|complete|status|refresh|logout`, `wcli doctor`,
`wcli schema`, `wcli version` and `wcli mcp serve` are tool
commands with no vendor endpoint of their own. `auth login`, `auth complete`,
`auth refresh` and `auth logout` call `oauth2 requesttoken`,
`signature getnonce` and `oauth2 revoke` internally. Over MCP,
`withings_auth_status` and `withings_version` are the diagnostic tools, and
`withings_auth_begin` and `withings_auth_complete` log in from the chat.

## How coverage is verified

- `TestRegistryCoversVendorSpec` parses the vendor OpenAPI document and fails
  if any operation lacks a registry entry with the same URL, method and
  action, or the reverse. A new upstream operation fails the test until the
  registry is updated.
- `TestParameterDescriptionsStartWithTheVendorText` fails when Withings
  rewords a parameter and the registry still carries the old text. The
  registry may add to the vendor text; `data_fields` and two `measure getmeas`
  parameters are paraphrased and named in the test.
- `TestEveryEndpointHasACommand` fails if a registry entry lacks a CLI command
  or a flag for one of its parameters.
- Parameter validation, date conversion, the 24-hour window rule, pagination,
  status-code mapping, retry rules and the MCP tool sets are covered by unit
  tests against a local fake server.
- `TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand`
  walks `internal/withingsapi/data/devices.json` (27 devices, 331 readings)
  and fails unless every reading is reachable through a decoded command and
  comes back named: a measure type needs its own key and a unit decision, a
  per-segment reading needs a name for every position, and an endpoint field
  must be requested by default and present, under its documented key, in the
  command's output. Readings Withings does not confirm and the one reading
  with no decoded command (partner survey answers) are listed in the test
  with the reason.
- `TestSecretReturningEndpointsAreNeverTools` fails if an endpoint marked
  `returns_secrets` is exposed over MCP under any flag combination, or if an
  endpoint whose documented response holds a token, secret or code is not
  marked.
- `TestEndToEndLifecycle` drives login, data calls, refresh and logout through
  the real binary code path against a strict in-process fake that rejects any
  request the vendor spec would not accept.

## Limits of this audit

- **One live account was used, after the audit.** v0.4.1 is verified against
  the vendor OpenAPI document and a strict in-process fake built from the
  spec and the guide. On 2026-12-02 the login and every decoded read command
  were run against one live account with a BodyFit scale; its findings are in
  DEVICE-READINGS.md ("Verified against a live BodyFit"). Activity, sleep,
  blood pressure, ECG and stethoscope reads returned empty lists there, and
  no write or partner operation was called live.
- **The loopback callback is confirmed for one app.** Withings accepted
  `http://localhost:8989/callback` as the Callback URL of the app used for
  the live run; whether it does for every app is unconfirmed. The headless
  `wcli auth login --print-url` / `--code` flow works with any callback
  URL the app has registered and is the fallback.
- **Partner endpoints are untested against Withings.** They are built from the
  spec; no partner contract was available.
- **Points the spec leaves open** are marked UNVERIFIED in
  [API-ENDPOINTS.md](API-ENDPOINTS.md) and in the affected commands' help:
  among them the `offset` input of `sleep getsummary`, the shape of
  `sleep get`'s `series`, and which of the two documented window limits
  `sleep get` enforces (the CLI assumes 24 hours).
- **Plan gating applies to data, not only endpoints.** On the free plan many
  advanced biomarkers are absent from the responses of public endpoints; see
  the measure-type table in [API-ENDPOINTS.md](API-ENDPOINTS.md).
