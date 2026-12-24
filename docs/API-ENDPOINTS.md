# Withings API endpoint reference

Generated from the official OpenAPI document served by the Withings developer site plus the developer guide. Machine-readable twin: `internal/withingsapi/data/endpoints.json` (one object per endpoint, full params). Raw spec: `internal/withingsapi/testdata/withings-openapi.yaml`.

Sources (retrieved 2026-12-01, checked again 2026-12-24):

- OpenAPI 3.0.3 spec: <https://developer.withings.com/openapi.yaml> (the same object is inlined in the Redoc page bundle at <https://developer.withings.com/api-reference>). `info.version` "2.0".
- Developer guide: <https://developer.withings.com/developer-guide/v3/...> (pages cited inline).
- API plans: <https://static.withings.com/content/api/plans/plans.html> (iframe of the "API plans" guide page).
- Vendor agent digest <https://developer.withings.com/llms.md>: used only as a secondary source; it contradicts the spec/guide in several places (see Gotchas).
- A handful of unauthenticated probes against `wbsapi.withings.net` (invalid token / missing params only) to confirm the error envelope. Marked "observed".

Anything that could not be confirmed from those sources is marked **UNVERIFIED**.

## 1. Protocol in one paragraph

RPC over HTTPS. Every call is `POST https://wbsapi.withings.net/<service>` with `Content-Type: application/x-www-form-urlencoded`, an `action=<name>` form field plus the action's parameters, and (for user-data calls) `Authorization: Bearer <access_token>`. The spec labels parameters as `in: query`, but all official samples send them in the form body; `endpoints.json` records them as `in: form`. The HTTP status is always 200 (observed), the outcome is in the JSON envelope `{"status": <int>, "body": {...}}`; `status` 0 means success. On errors the envelope carries an extra top-level `"error": "<message>"` string and `body` may be `{}` or missing (observed, not in the spec). Three services are NOT under `/v2/`: `measure` (only `getmeas`), `notify` (all actions) and the browser authorize URL. Host for the default EU cloud is `wbsapi.withings.net`; contracted US-cloud partners get a different host (not covered by the spec).

## 2. Coverage table

63 endpoints: 62 RPC actions + the browser authorize URL. Public: 22. Partner/contract only: 41.

| # | Service | Action | Method + URL | Auth | Scopes (any of) | Audience | Pagination | List key | Summary |
|---|---|---|---|---|---|---|---|---|---|
| 1 | oauth2 | `authorize2` | GET `account.withings.com/oauth2_user/authorize2` | none | - | public | none | - | Authorization URL |
| 2 | oauth2 | `createclient` | POST `wbsapi.withings.net/v2/oauth2` | client_signature | - | partner | none | - | OAuth 2.0 - Create OAuth2.0 application |
| 3 | oauth2 | `getdemoaccess` | POST `wbsapi.withings.net/v2/oauth2` | client_signature | - | public | none | - | OAuth 2.0 - Get access to demo account |
| 4 | oauth2 | `listusers` | POST `wbsapi.withings.net/v2/oauth2` | client_signature | - | partner | more+offset | - | OAuth 2.0 - Get user list |
| 5 | oauth2 | `recoverauthorizationcode` | POST `wbsapi.withings.net/v2/oauth2` | client_signature | - | partner | none | - | OAuth 2.0 - Retrieve a new authorization code |
| 6 | oauth2 | `requesttoken` | POST `wbsapi.withings.net/v2/oauth2` | client_signature (or client_secret) | - | public | none | - | OAuth 2.0 - Request Access and Refresh Tokens |
| 7 | oauth2 | `revoke` | POST `wbsapi.withings.net/v2/oauth2` | client_signature | - | public | none | - | OAuth 2.0 - Revoke user access |
| 8 | signature | `getnonce` | POST `wbsapi.withings.net/v2/signature` | client_signature | - | public | none | - | Signature v2 - Getnonce |
| 9 | measure | `getmeas` | POST `wbsapi.withings.net/measure` | bearer | user.metrics | public | more+offset | `measuregrps` | Measure - Getmeas |
| 10 | measure | `confirmuser` | POST `wbsapi.withings.net/v2/measure` | bearer | user.metrics | partner | none | - | Measure v2 - Confirmuser |
| 11 | measure | `getactivity` | POST `wbsapi.withings.net/v2/measure` | bearer | user.activity | public | more+offset | `activities` | Measure v2 - Getactivity |
| 12 | measure | `getintradayactivity` | POST `wbsapi.withings.net/v2/measure` | bearer | user.activity | public | none | `series` | Measure v2 - Getintradayactivity |
| 13 | measure | `getworkouts` | POST `wbsapi.withings.net/v2/measure` | bearer | user.activity | public | more+offset | `series` | Measure v2 - Getworkouts |
| 14 | heart | `get` | POST `wbsapi.withings.net/v2/heart` | bearer (or client_signature) | user.metrics | public | none | `signal` | Heart v2 - Get |
| 15 | heart | `list` | POST `wbsapi.withings.net/v2/heart` | bearer | user.metrics | public | more+offset | `series` | Heart v2 - List |
| 16 | stetho | `get` | POST `wbsapi.withings.net/v2/stetho` | bearer | user.metrics | public | none | `signal` | Stetho v2 - Get |
| 17 | stetho | `list` | POST `wbsapi.withings.net/v2/stetho` | bearer | user.metrics | public | more+offset | `series` | Stetho v2 - List |
| 18 | sleep | `get` | POST `wbsapi.withings.net/v2/sleep` | bearer | user.activity | public | none | `series` | Sleep v2 - Get |
| 19 | sleep | `getsummary` | POST `wbsapi.withings.net/v2/sleep` | bearer | user.activity | public | more+offset | `series` | Sleep v2 - Getsummary |
| 20 | user | `activate` | POST `wbsapi.withings.net/v2/user` | client_signature | - | partner | none | `devices` | User v2 - Activate |
| 21 | user | `addtorpm` | POST `wbsapi.withings.net/v2/user` | client_signature | - | partner | none | - | User v2 - Addtorpm |
| 22 | user | `get` | POST `wbsapi.withings.net/v2/user` | client_signature | - | partner | none | - | User v2 - Get |
| 23 | user | `getdevice` | POST `wbsapi.withings.net/v2/user` | bearer | user.info | public | none | `devices` | User v2 - Getdevice |
| 24 | user | `getgoals` | POST `wbsapi.withings.net/v2/user` | bearer | user.metrics, user.info | public | none | - | User v2 - Getgoals |
| 25 | user | `link` | POST `wbsapi.withings.net/v2/user` | bearer | user.info | partner | none | `devices` | User v2 - Link |
| 26 | user | `unlink` | POST `wbsapi.withings.net/v2/user` | bearer | user.info | partner | none | - | User v2 - Unlink |
| 27 | notify | `get` | POST `wbsapi.withings.net/notify` | bearer | user.activity, user.metrics | public | none | - | Notify - Get |
| 28 | notify | `list` | POST `wbsapi.withings.net/notify` | bearer | user.activity, user.metrics, user.info, user.sleepevents | public | none | `profiles` | Notify - List |
| 29 | notify | `revoke` | POST `wbsapi.withings.net/notify` | bearer | user.activity, user.metrics | public | none | - | Notify - Revoke |
| 30 | notify | `subscribe` | POST `wbsapi.withings.net/notify` | bearer (or client_signature) | user.activity, user.metrics, user.info, user.sleepevents | public | none | - | Notify - Subscribe |
| 31 | notify | `update` | POST `wbsapi.withings.net/notify` | bearer | user.activity, user.metrics | public | none | - | Notify - Update |
| 32 | rawdata | `activate` | POST `wbsapi.withings.net/v2/rawdata` | bearer | - | partner | none | - | Rawdata v2 - Activate |
| 33 | rawdata | `deactivate` | POST `wbsapi.withings.net/v2/rawdata` | bearer | - | partner | none | - | Rawdata v2 - Deactivate |
| 34 | rawdata | `get` | POST `wbsapi.withings.net/v2/rawdata` | bearer | - | partner | more+offset | `rawdata` | Rawdata v2 - Get |
| 35 | device | `disablefeature` | POST `wbsapi.withings.net/v2/device` | client_signature | - | partner | none | - | Device v2 - Disablefeature |
| 36 | device | `enablefeature` | POST `wbsapi.withings.net/v2/device` | client_signature | - | partner | none | - | Device v2 - Enablefeature |
| 37 | device | `endpartnerprogram` | POST `wbsapi.withings.net/v2/device` | client_signature | - | partner | none | - | Device v2 - Endpartnerprogram |
| 38 | device | `getfeatures` | POST `wbsapi.withings.net/v2/device` | client_signature | - | partner | none | `features` | Device v2 - Getfeatures |
| 39 | dropshipment | `createorder` | POST `wbsapi.withings.net/v2/dropshipment` | client_signature | - | partner | none | `orders` | Dropshipment v2 - Createorder |
| 40 | dropshipment | `createuserorder` | POST `wbsapi.withings.net/v2/dropshipment` | client_signature | - | partner | none | `orders` | Dropshipment v2 - Createuserorder |
| 41 | dropshipment | `delete` | POST `wbsapi.withings.net/v2/dropshipment` | client_signature | - | partner | none | - | Dropshipment v2 - Delete |
| 42 | dropshipment | `getorderstatus` | POST `wbsapi.withings.net/v2/dropshipment` | client_signature | - | partner DEPRECATED | none | `orders` | Dropshipment v2 - Getorderstatus |
| 43 | dropshipment | `update` | POST `wbsapi.withings.net/v2/dropshipment` | client_signature | - | partner | none | `orders` | Dropshipment v2 - Update |
| 44 | order | `getdetail` | POST `wbsapi.withings.net/v2/order` | client_signature | - | partner | none | `orders` | Order v2 - Getdetail |
| 45 | survey | `activate` | POST `wbsapi.withings.net/v2/survey` | client_signature | - | partner | none | - | Survey v2 - Activate |
| 46 | survey | `deactivate` | POST `wbsapi.withings.net/v2/survey` | client_signature | - | partner | none | - | Survey v2 - Deactivate |
| 47 | survey | `get` | POST `wbsapi.withings.net/v2/survey` | client_signature | - | partner | none | - | Survey v2 - Get |
| 48 | survey | `list` | POST `wbsapi.withings.net/v2/survey` | client_signature | - | partner | more+offset | `surveys` | Survey v2 - List |
| 49 | survey | `listusers` | POST `wbsapi.withings.net/v2/survey` | client_signature | - | partner | none | `users` | Survey v2 - Listusers |
| 50 | answers | `get` | POST `wbsapi.withings.net/v2/answers` | client_signature | - | partner | none | `answers` | Answers v2 - Get |
| 51 | nudge | `create` | POST `wbsapi.withings.net/v2/nudge` | client_signature | - | partner | none | - | Nudge v2 - Create |
| 52 | nudge | `delete` | POST `wbsapi.withings.net/v2/nudge` | client_signature | - | partner | none | - | Nudge v2 - Delete |
| 53 | nudge | `get` | POST `wbsapi.withings.net/v2/nudge` | client_signature | - | partner | none | - | Nudge v2 - Get |
| 54 | nudge | `list` | POST `wbsapi.withings.net/v2/nudge` | client_signature | - | partner | more+offset | `nudges` | Nudge v2 - List |
| 55 | nudge | `update` | POST `wbsapi.withings.net/v2/nudge` | client_signature | - | partner | none | - | Nudge v2 - Update |
| 56 | nudgecampaign | `addusers` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | none | - | Nudgecampaign v2 - Addusers |
| 57 | nudgecampaign | `create` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | none | - | Nudgecampaign v2 - Create |
| 58 | nudgecampaign | `delete` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | none | - | Nudgecampaign v2 - Delete |
| 59 | nudgecampaign | `get` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | none | - | Nudgecampaign v2 - Get |
| 60 | nudgecampaign | `list` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | more+offset | `campaigns` | Nudgecampaign v2 - List |
| 61 | nudgecampaign | `listusers` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | more+offset | `users` | Nudgecampaign v2 - Listusers |
| 62 | nudgecampaign | `removeusers` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | none | - | Nudgecampaign v2 - Removeusers |
| 63 | nudgecampaign | `update` | POST `wbsapi.withings.net/v2/nudgecampaign` | client_signature | - | partner | none | - | Nudgecampaign v2 - Update |

Counts by service:

| Service | Public | Partner | Total |
|---|---|---|---|
| oauth2 | 4 | 3 | 7 |
| signature | 1 | 0 | 1 |
| measure | 4 | 1 | 5 |
| heart | 2 | 0 | 2 |
| stetho | 2 | 0 | 2 |
| sleep | 2 | 0 | 2 |
| user | 2 | 5 | 7 |
| notify | 5 | 0 | 5 |
| rawdata | 0 | 3 | 3 |
| device | 0 | 4 | 4 |
| dropshipment | 0 | 5 | 5 |
| order | 0 | 1 | 1 |
| survey | 0 | 5 | 5 |
| answers | 0 | 1 | 1 |
| nudge | 0 | 5 | 5 |
| nudgecampaign | 0 | 8 | 8 |
| **all** | 22 | 41 | 63 |

Audience rule used: "public" = usable by any app created in the self-serve developer dashboard (Public Health Data API); "partner" = the spec or guide says a Withings contract / Pro Solution / RPM / research agreement is required, or the feature only exists for partner-managed devices. Per-endpoint reasons are in `endpoints.json` (`audience_reason`). Note that plan gating also applies to *data*: on the free plan many "advanced biomarkers" are not returned even by public endpoints (section 13).

## 3. OAuth 2.0

Authorization Code flow only. No PKCE, no implicit, no device flow, no client-credentials is documented.

### 3.1 Authorize (browser)

`GET https://account.withings.com/oauth2_user/authorize2`

| Param | Required | Value |
|---|---|---|
| response_type | yes | constant `code` |
| client_id | yes | app Client ID |
| state | yes | opaque CSRF value, echoed back; must be validated |
| scope | yes | COMMA-separated list, e.g. `user.info,user.metrics,user.activity` |
| redirect_uri | yes | must be one of the "Callback Url" values registered on the app |
| mode | no | `demo` = auto-login as the demo user (section 3.6) |

Result: browser redirect to `redirect_uri?code=<code>&state=<state>`. **The code is valid for 30 seconds.** (Codes returned by partner actions `user activate` / `dropshipment createuserorder` are valid 10 minutes.)

### 3.2 Token exchange

`POST https://wbsapi.withings.net/v2/oauth2`, form body:

| Param | Code exchange | Refresh |
|---|---|---|
| action | `requesttoken` | `requesttoken` |
| grant_type | `authorization_code` | `refresh_token` |
| client_id | required | required |
| client_secret | required (or nonce+signature) | required (or nonce+signature) |
| code | required | - |
| redirect_uri | required, same value as in authorize | - |
| refresh_token | - | required (the current one) |
| nonce + signature | alternative to client_secret | alternative to client_secret |

Response `body`: `userid`, `access_token`, `refresh_token`, `expires_in` (10800), `scope` (comma separated, only what the user accepted), `csrf_token`, `token_type` ("Bearer"). Note the action is `requesttoken` although the spec operationId is `oauth2-getaccesstoken`. Standard OAuth libraries will not work unmodified: the `action` field, the `{status, body}` envelope (tokens are under `body`), HTTP 200 on failure and comma-separated scopes are all non-standard.

### 3.3 Lifetimes and rotation (guide: access-and-refresh-tokens)

| Item | Lifetime |
|---|---|
| authorization code | 30 seconds |
| access_token | 3 hours (`expires_in` 10800) |
| refresh_token | 1 year |
| previous refresh_token after a refresh | expires 8 hours after the new one is issued, or as soon as the new access_token is used |

Every refresh returns a new `refresh_token`; always overwrite the stored one. Persist `userid`: it never changes, it is the key in notifications, and `oauth2 revoke` needs it.

### 3.4 Scopes (guide: oauth-authorization-url)

| Scope | Unlocks |
|---|---|
| `user.metrics` | measure getmeas, heart list/get, stetho list/get, measure v2 confirmuser, user getgoals; notify get/list/update/revoke/subscribe |
| `user.activity` | measure v2 getactivity/getintradayactivity/getworkouts, sleep get/getsummary; notify get/list/update/revoke/subscribe |
| `user.info` | user getdevice, user getgoals, user link/unlink (and partner-only user get); notify list/subscribe |
| `user.sleepevents` | only notifications for sleep events (bed in, bed out, inflate done): notify list/subscribe |

Scope needed for `rawdata` is not documented (**UNVERIFIED**). A full-coverage CLI should request `user.info,user.metrics,user.activity,user.sleepevents`.

### 3.5 Redirect URI rules

- Must be registered as the app's "Callback Url" in the developer dashboard; several can be registered (comma separated in the dashboard field); path and query string are allowed (`https://mydomain.com/relative_path?args=value`). The `redirect_uri` sent to `requesttoken` must equal the one used in authorize.
- **Loopback / `http://localhost`: not explicitly documented for redirect URIs (UNVERIFIED).** Evidence in favour: the official code snippets use `REDIRECT_URI = 'localhost:3000'`; the guide says an application whose URL "uses HTTP, localhost, or a non-standard port" is put in *restricted mode* limited to 10 linked users, "intended for development and testing only" (stated on the notification-subscribe page about callback URLs). No documented restriction on port or path; no documented wildcard/any-port loopback rule, so assume exact string match against the registered value and make the CLI's port and path fixed or configurable (e.g. `http://localhost:<port>/callback` registered verbatim).
- **PKCE: not supported / not documented** (no `code_challenge` anywhere in the spec or guide; **UNVERIFIED** whether the server ignores it). A client secret (or a signature derived from it) is always required, so there is no public-client mode: the CLI user must supply their own `client_id` and `client_secret`.
- Because the code lives 30 seconds, the CLI must exchange it immediately inside the loopback handler; copy-paste flows will often time out.

### 3.6 Demo user

- Browser: add `mode=demo` to the authorize URL. You land on the consent page already logged in as a demo user; accepting yields a normal `code`, exchanged normally for `access_token`/`refresh_token`.
- Headless: `POST /v2/oauth2` `action=getdemoaccess` with `client_id`, `nonce`, `signature`, `scope_oauth2=<comma scopes>` returns `body: {access_token, refresh_token, expires_in}` for "a demo account containing dummy data" (no `userid`/`scope` keys in the spec).

### 3.7 Revoke

`POST /v2/oauth2` `action=revoke` with `client_id`, `nonce`, `signature`, `userid`. It is signed, takes the **userid** (not a token), invalidates that user's access and refresh tokens for the app and automatically unsubscribes their notifications. There is no RFC 7009 token-revocation endpoint.

## 4. Signature and nonce

Guide: get-access/sign-your-requests; spec: signature v2 getnonce.

1. Get a nonce: `POST https://wbsapi.withings.net/v2/signature` with `action=getnonce`, `client_id`, `timestamp` (current unix seconds) and `signature`.
   `signature = lowercase_hex(HMAC_SHA256(key = client_secret, message = "getnonce," + client_id + "," + timestamp))`
   i.e. the VALUES of `action`, `client_id`, `timestamp`, ordered alphabetically by key name, joined with commas. Response: `body.nonce`.
2. Sign the real call: `signature = lowercase_hex(HMAC_SHA256(key = client_secret, message = action + "," + client_id + "," + nonce))` (values of `action`, `client_id`, `nonce`, alphabetical by key). Send `client_id`, `nonce`, `signature` as form fields next to the action's own parameters. Only these three values are signed; the other parameters are not part of the message.
3. A nonce is valid 30 minutes and is single use: one fresh `getnonce` per signed call. Allowed clock skew for `timestamp` is not documented (**UNVERIFIED**).

`llms.md` describes a different scheme (all params as sorted `key=value` pairs plus `signature_type=hmac_sha256`). It matches neither the guide, its code snippets, nor the API reference; do not implement it.

Actions that REQUIRE a signature (39):

| Service | Action | Audience | Signed message |
|---|---|---|---|
| oauth2 | `createclient` | partner | action,client_id,nonce |
| oauth2 | `getdemoaccess` | public | action,client_id,nonce |
| oauth2 | `listusers` | partner | action,client_id,nonce |
| oauth2 | `recoverauthorizationcode` | partner | action,client_id,nonce |
| oauth2 | `requesttoken` | public | action,client_id,nonce (or client_secret instead) |
| oauth2 | `revoke` | public | action,client_id,nonce |
| signature | `getnonce` | public | action,client_id,timestamp |
| user | `activate` | partner | action,client_id,nonce |
| user | `addtorpm` | partner | action,client_id,nonce |
| user | `get` | partner | action,client_id,nonce |
| device | `disablefeature` | partner | action,client_id,nonce |
| device | `enablefeature` | partner | action,client_id,nonce |
| device | `endpartnerprogram` | partner | action,client_id,nonce |
| device | `getfeatures` | partner | action,client_id,nonce |
| dropshipment | `createorder` | partner | action,client_id,nonce |
| dropshipment | `createuserorder` | partner | action,client_id,nonce |
| dropshipment | `delete` | partner | action,client_id,nonce |
| dropshipment | `getorderstatus` | partner | action,client_id,nonce |
| dropshipment | `update` | partner | action,client_id,nonce |
| order | `getdetail` | partner | action,client_id,nonce |
| survey | `activate` | partner | action,client_id,nonce |
| survey | `deactivate` | partner | action,client_id,nonce |
| survey | `get` | partner | action,client_id,nonce |
| survey | `list` | partner | action,client_id,nonce |
| survey | `listusers` | partner | action,client_id,nonce |
| answers | `get` | partner | action,client_id,nonce |
| nudge | `create` | partner | action,client_id,nonce |
| nudge | `delete` | partner | action,client_id,nonce |
| nudge | `get` | partner | action,client_id,nonce |
| nudge | `list` | partner | action,client_id,nonce |
| nudge | `update` | partner | action,client_id,nonce |
| nudgecampaign | `addusers` | partner | action,client_id,nonce |
| nudgecampaign | `create` | partner | action,client_id,nonce |
| nudgecampaign | `delete` | partner | action,client_id,nonce |
| nudgecampaign | `get` | partner | action,client_id,nonce |
| nudgecampaign | `list` | partner | action,client_id,nonce |
| nudgecampaign | `listusers` | partner | action,client_id,nonce |
| nudgecampaign | `removeusers` | partner | action,client_id,nonce |
| nudgecampaign | `update` | partner | action,client_id,nonce |

Actions where signature is an ALTERNATIVE to the bearer token: heart `get`; notify `subscribe`. (notify subscribe: only for appli 53; heart get: with `signal_token` instead of `signalid`.)

Public-audience actions that need signing, and therefore the minimum a public CLI must implement: `signature getnonce`, `oauth2 getdemoaccess`, `oauth2 revoke` (and optionally signed `oauth2 requesttoken`).

## 5. Response `status` codes

Spec ("Response Status"): Withings only publishes error *families*; some services add a detail message. HTTP status is 200 in every case observed, so always branch on `status`.

| Family | status values | What to do |
|---|---|---|
| Operation was successful | 0 | success |
| Authentication failed | 100..102, 200, 401 | access token missing/invalid/expired: refresh once and retry; if refresh fails, re-authorize |
| Invalid params | 201..213, 216..218, 220..221, 223, 225, 227..230, 234..236, 238, 240..252, 254, 260..267, 271..272, 275..276, 283..288, 290, 293..295, 297, 300..304, 321, 323..353, 380..382, 400, 501..511, 523, 532, 3017..3019 | caller error (also returned for missing/invalid client credentials): do not retry |
| Unauthorized | 214, 277, 2553, 2555 | not allowed to call this service (scope, plan or contract): do not retry |
| Too many request | 601 | rate limited: back off and retry |
| Not implemented | 2554 | unknown service or action (also returned for a wrong URL/version prefix) |
| Timeout | 522 | server timeout: retry with backoff |
| Bad state | 524 | operation not valid in the current state: do not retry blindly |
| An error occurred | 215, 219, 222, 224, 226, 231..233, 237, 253, 255..259, 268..270, 273..274, 278..282, 289, 291..292, 296, 298, 305..320, 322, 370..375, 383, 391, 402, 516..521, 525..531, 533, 602, 700, 1051..1054, 2551..2552, 2556..2559, 3000..3016, 3020..3024, 5000..5006, 6000, 6010..6011, 9000, 10000 | generic server-side or state error: check tokens/params, retry with backoff, then report |

The same table in numeric order (verbatim from the spec):

| status | Meaning |
|---|---|
| 0 | Operation was successful |
| 100..102 | Authentication failed |
| 200 | Authentication failed |
| 201..213 | Invalid params |
| 214 | Unauthorized |
| 215 | An error occurred |
| 216..218 | Invalid params |
| 219 | An error occurred |
| 220..221 | Invalid params |
| 222 | An error occurred |
| 223 | Invalid params |
| 224 | An error occurred |
| 225 | Invalid params |
| 226 | An error occurred |
| 227..230 | Invalid params |
| 231..233 | An error occurred |
| 234..236 | Invalid params |
| 237 | An error occurred |
| 238 | Invalid params |
| 240..252 | Invalid params |
| 253 | An error occurred |
| 254 | Invalid params |
| 255..259 | An error occurred |
| 260..267 | Invalid params |
| 268..270 | An error occurred |
| 271..272 | Invalid params |
| 273..274 | An error occurred |
| 275..276 | Invalid params |
| 277 | Unauthorized |
| 278..282 | An error occurred |
| 283..288 | Invalid params |
| 289 | An error occurred |
| 290 | Invalid params |
| 291..292 | An error occurred |
| 293..295 | Invalid params |
| 296 | An error occurred |
| 297 | Invalid params |
| 298 | An error occurred |
| 300..304 | Invalid params |
| 305..320 | An error occurred |
| 321 | Invalid params |
| 322 | An error occurred |
| 323..353 | Invalid params |
| 370..375 | An error occurred |
| 380..382 | Invalid params |
| 383 | An error occurred |
| 391 | An error occurred |
| 400 | Invalid params |
| 401 | Authentication failed |
| 402 | An error occurred |
| 501..511 | Invalid params |
| 516..521 | An error occurred |
| 522 | Timeout |
| 523 | Invalid params |
| 524 | Bad state |
| 525..531 | An error occurred |
| 532 | Invalid params |
| 533 | An error occurred |
| 601 | Too many request |
| 602 | An error occurred |
| 700 | An error occurred |
| 1051..1054 | An error occurred |
| 2551..2552 | An error occurred |
| 2553 | Unauthorized |
| 2554 | Not implemented |
| 2555 | Unauthorized |
| 2556..2559 | An error occurred |
| 3000..3016 | An error occurred |
| 3017..3019 | Invalid params |
| 3020..3024 | An error occurred |
| 5000..5006 | An error occurred |
| 6000 | An error occurred |
| 6010..6011 | An error occurred |
| 9000 | An error occurred |
| 10000 | An error occurred |

Codes with a documented or observed specific meaning:

| status | Meaning | Source |
|---|---|---|
| 0 | success | spec |
| 401 | invalid/expired access token. Envelope: `{"status":401,"body":{},"error":"XRequestID: Not provided invalid_token: The access token provided is invalid"}` | observed (invalid bearer token) |
| 501 | `Invalid Session: sessionid missing` (some actions when no credentials are sent) | observed |
| 503 | `Invalid Params: Missing params` / `Invalid Params: invalid client id/secret`; also the dropshipment "AddressError" example (`body.invalid_address_customer_ref_ids`) | observed + spec example |
| 277 | dropshipment delete on an already shipped order | spec (dropshipment delete) |
| 601 | Too many requests | spec |
| 2554 | Not implemented: unknown action or service path | spec + observed |
| 100, 214, 247, 250, 286, 293, 294, 304, 305, 342, 343 | llms.md gives individual meanings (100 no data found, 247 invalid userid, 250 userid absent/mismatch, 286 no such subscription, 293 callback URL absent/incorrect, 294 no notification callback, 304 authorization code absent/incorrect, 305 missing parameter, 342 OAuth credentials absent/incorrect, 343 access token absent/invalid). Several disagree with the family table above (e.g. 100, 214): **UNVERIFIED**, use only for nicer messages | llms.md |

Suggested CLI mapping: `0` ok; `100-102, 200, 401` => auth error (try one refresh); `601` => rate limit (retry with backoff); `522` => timeout (retry); `2554` => not implemented; `214, 277, 2553, 2555` => forbidden/not entitled; listed "Invalid params" ranges => usage error; everything else => upstream error. Always surface the top-level `error` string when present.

## 6. Rate limits and plans

- Standard (free) plan: **120 requests per minute across the whole application** (guide: notification-overview "Why webhooks"). Exceeding it returns `status` 601 "Too many request". No `Retry-After` header is documented (**UNVERIFIED**): use exponential backoff.
- Enterprise / Advanced Biomarkers plans: "1,500+ requests/minute" (plans page).
- llms.md best practice: do not poll more than once every 10 minutes per user; prefer notifications + `lastupdate`.
- Free plan ("Start for Free"): 100 active users until Withings reviews the app (plans page, 2026-12-24); applications whose callback URL uses HTTP, localhost or a non-standard port stay in "restricted mode" capped at 10 linked users.
- **Withings+ requirement**: per the plans page, Withings accounts created after October 12, 2026 need an active Withings+ membership to share health data with a free-plan app (accounts created before are unaffected; Enterprise can lift it).
- Free plan data: "Core biomarkers: Activity, Sleep, Body, Heart". "FDA/CE cleared biomarkers: ECG, AFib, SpO2, vascular age, AHI, EDA/NHS", risk scores and questionnaires need the Advanced Biomarkers plan (section 13 lists which fields).

## 7. Date parameters and windows per endpoint

| Endpoint | Date params | Format | Rule / window |
|---|---|---|---|
| measure getmeas | `startdate`, `enddate` or `lastupdate` | unix epoch seconds | all optional; use `lastupdate` INSTEAD of start/end for sync (returns everything created or modified after it). No documented max window; paginated with more/offset |
| measure v2 getactivity | `startdateymd` + `enddateymd` or `lastupdate` | YYYY-MM-DD / epoch seconds | one of the two groups is required; mutually exclusive. No documented max window; paginated |
| measure v2 getintradayactivity | `startdate`, `enddate` | unix epoch seconds | optional. **Max 24 h**: longer ranges silently return only the first 24 h after `startdate`. No dates = most recent data. No pagination |
| measure v2 getworkouts | `startdateymd` + `enddateymd` or `lastupdate` | YYYY-MM-DD / epoch seconds | mutually exclusive groups; `enddateymd` required when `startdateymd` is given. Paginated |
| sleep v2 get | `startdate`, `enddate` | unix epoch seconds | both REQUIRED. Operation text: **max 24 h** (only first 24 h returned); a field description says "up to 7 days maximum" (conflict, **UNVERIFIED**): chunk by 24 h. No pagination |
| sleep v2 getsummary | `startdateymd` + `enddateymd` or `lastupdate` | YYYY-MM-DD / epoch seconds | mutually exclusive groups ("startdateymd required if no lastupdate"). Paginated (offset input undocumented, see Gotchas) |
| heart v2 list | `startdate`, `enddate` | unix epoch seconds | optional; paginated |
| stetho v2 list | `startdate`, `enddate` | unix epoch seconds | optional; paginated |
| rawdata v2 get | `startdate`, `enddate` | unix epoch seconds | both required; paginated |
| rawdata v2 activate | `enddate` | unix epoch seconds | when capture stops |
| answers v2 get | `startdate` (required), `enddate` | unix epoch seconds | partner |
| nudgecampaign create/update | `startdate`, `enddate` | unix epoch seconds | campaign validity |
| signature getnonce | `timestamp` | unix epoch seconds | current time |

`lastupdate` recipe (guide: tutorials/how-to-compute-lastupdate): store `max(modified)` of the records already ingested per data type and pass it as `lastupdate`; the API returns everything created or modified after it. llms.md alternatively suggests storing `body.updatetime` from getmeas. Response records carry `modified` (epoch) on measure groups, activities, workouts, sleep summaries and heart series. YMD dates are interpreted in the user's timezone (records return a `timezone` field); exact boundary semantics are not documented (**UNVERIFIED**).

## 8. Pagination

Single style everywhere: response `body.more` + `body.offset`; request the next page with the same parameters plus `offset=<body.offset>`; loop until `more` is false/0. `more` is an **integer** (0/1) on `measure getmeas` and a **boolean** on all other endpoints, so decode it as "truthy". No page-size parameter exists. Endpoints: oauth2 `listusers`, measure `getmeas`, measure `getactivity`, measure `getworkouts`, heart `list`, stetho `list`, sleep `getsummary`, rawdata `get`, survey `list`, nudge `list`, nudgecampaign `list`, nudgecampaign `listusers`. `getintradayactivity` and `sleep get` are not paginated: they are window-limited instead.

## 9. `measure getmeas`: measure types, value decoding, categories

`real_value = value * 10^unit` (e.g. `value=65750, unit=-3` => 65.750 kg; `value=20, unit=-1` => 2). Values are SI: kilograms, meters, Celsius. Request one type with `meastype=<id>` or several with `meastypes=1,4,12` (comma separated); omit both to get every type.

| meastype | Meaning (spec text) | Unit | Plan note |
|---|---|---|---|
| 1 | Weight (kg) | kg |  |
| 4 | Height (meter) | m |  |
| 5 | Fat Free Mass (kg) | kg |  |
| 6 | Fat Ratio (%) | % |  |
| 8 | Fat Mass Weight (kg) | kg |  |
| 9 | Diastolic Blood Pressure (mmHg) | mmHg |  |
| 10 | Systolic Blood Pressure (mmHg) | mmHg |  |
| 11 | Heart Pulse (bpm) - only for BPM and scale devices | bpm |  |
| 12 | Temperature (celsius) | °C |  |
| 54 | SP02 (%) | % |  |
| 71 | Body Temperature (celsius) | °C |  |
| 73 | Skin Temperature (celsius) | °C | Advanced Biomarkers |
| 76 | Muscle Mass (kg) | kg |  |
| 77 | Hydration (kg) | kg |  |
| 88 | Bone Mass (kg) | kg |  |
| 91 | Pulse Wave Velocity (m/s) | m/s | Advanced Biomarkers |
| 123 | VO2 max is a numerical measurement of your body’s ability to consume oxygen (ml/min/kg). | ml/min/kg | Advanced Biomarkers |
| 130 | Atrial fibrillation result | classification code (see below) | Advanced Biomarkers |
| 135 | QRS interval duration based on ECG signal | ms (llms.md; unit not in spec) | Advanced Biomarkers |
| 136 | PR interval duration based on ECG signal | ms (llms.md; unit not in spec) | Advanced Biomarkers |
| 137 | QT interval duration based on ECG signal | ms (llms.md; unit not in spec) | Advanced Biomarkers |
| 138 | Corrected QT interval duration based on ECG signal | ms (llms.md; unit not in spec) | Advanced Biomarkers |
| 139 | Atrial fibrillation result from PPG | classification (not detailed in spec) | Advanced Biomarkers |
| 147 | Urinary pH | pH |  |
| 148 | Urine Specific Gravity | unitless (specific gravity) |  |
| 151 | Urinary Nitrites (µmol/L) | µmol/L |  |
| 155 | Vascular age | years (unit not stated in spec) | Advanced Biomarkers |
| 167 | Nerve Health Score Conductance 2 electrodes Feet | score | Advanced Biomarkers |
| 168 | Extracellular Water in kg | kg | Advanced Biomarkers |
| 169 | Intracellular Water in kg | kg | Advanced Biomarkers |
| 170 | Visceral Fat (without unity) | unitless index | Advanced Biomarkers |
| 173 | Fat Free Mass for segments | kg, one measure per body segment (see `position`) | Advanced Biomarkers |
| 174 | Fat Mass for segments in mass unit | kg, one measure per body segment | Advanced Biomarkers |
| 175 | Muscle Mass for segments | kg, one measure per body segment | Advanced Biomarkers |
| 182 | Blood Glucose (mg/dL) - only for Smart Meter glucometers | mg/dL |  |
| 196 | Nerve Response Score (NRS) | score | Advanced Biomarkers |
| 204 | Urinary Ketones (mmol/L) | mmol/L |  |
| 205 | Urinary Vitamin C (mmol/L) | mmol/L |  |
| 226 | Basal Metabolic Rate (BMR) | kcal/day (Body Scan guide page) | Advanced Biomarkers |
| 227 | Metabolic Age | years (unit not stated in spec) |  |
| 229 | Electrochemical Skin Conductance (ESC) | not stated in spec |  |
| 248 | Urinary Calcium (mmol/L) | mmol/L |  |
| 249 | Urinary Creatinine (mmol/L) | mmol/L |  |
| 251 | Urinary Calcium/Creatinine Ratio (mmol/mmol) | mmol/mmol |  |
| 302 | SpO2 (%) - only for Smart Meter pulse oximeters | % |  |
| 303 | Heart Pulse (bpm) - only for Smart Meter pulse oximeters | bpm |  |

46 types are listed by the spec. "Plan note" comes from the guide page data-api/all-available-health-data (130 is listed as advanced for watches but standard for BeamO). Additional ids mentioned only in guide pages: 158 Nerve Health Score left foot, 159 Nerve Health Score right foot (Body Scan page). llms.md lists "140 Vascular Age" which contradicts the spec (155): treat 140 as **UNVERIFIED**. Unknown ids can appear in responses; the CLI must pass them through.

`category` (request filter and `measuregrps[].category`): `1` real measures, `2` user objectives (goals).

meastype 130 (AFib result from ECG) `value` codes:

| value | Meaning |
|---|---|
| 0 | Negative |
| 1 | Positive |
| 2 | Inconclusive |
| 3 | No signal |
| 4 | Other |
| 5 | Noise |
| 6 | Low Heart Rate |
| 7 | High Heart Rate |
| 8 | Inconclusive US |
| 9 | Negative normal HR |
| 10 | Negative high HR |
| 11 | Positive normal HR |
| 12 | Positive high HR |
| 13 | No Diagnosis |

`measuregrps[].attrib` (how the measure was attributed):

| attrib | Meaning |
|---|---|
| 0 | The measuregroup has been captured by a device and is known to belong to this user (and is not ambiguous) |
| 1 | The measuregroup has been captured by a device but may belong to other users as well as this one (it is ambiguous) |
| 2 | The measuregroup has been entered manually for this particular user |
| 4 | The measuregroup has been entered manually during user creation (and may not be accurate) |
| 5 | Measure auto, it's only for the Blood Pressure Monitor. This device can make many measures and computed the best value |
| 7 | Measure confirmed. You can get this value if the user confirmed a detected activity |
| 8 | Same as attrib 0 |
| 15 | The measure has been performed in specific guided conditions. Apply to Nerve Health Score |

`measures[].position` (also `wearposition` in heart get, `position` in stetho get):

| position | Meaning |
|---|---|
| 0 | Right Wrist |
| 1 | Left Wrist |
| 2 | Right Arm |
| 3 | Left Arm |
| 4 | Right Foot |
| 5 | Left Foot |
| 6 | Between Legs |
| 8 | Left part of the body |
| 9 | Right part of the body |
| 10 | Left leg |
| 11 | Right leg |
| 12 | Torso |
| 13 | Left hand |
| 14 | Right hand |
| 15 | Cardiovascular aortic area |
| 16 | Cardiovascular pulmonic area |
| 17 | Cardiovascular tricuspid area |
| 18 | Cardiovascular mitral area |
| 19 | Cardiovascular apex area |
| 20 | Pulmonary front upper right area |
| 21 | Pulmonary front upper left area |
| 22 | Pulmonary front bottom right area |
| 23 | Pulmonary front bottom left area |
| 24 | Pulmonary back upper left area |
| 25 | Pulmonary back upper right area |
| 26 | Pulmonary back bottom left area |
| 27 | Pulmonary back bottom right area |
| 28 | Wide mode area |
| 29 | Between arms |
| 30 | Hold Right |
| 31 | Hold Left |

## 10. `data_fields` lists

Comma-separated. For getactivity, getworkouts, sleep get and sleep getsummary most metrics are documented as "Use data_fields to request this data", i.e. they are NOT returned unless asked for: the CLI should send the full list by default. For getintradayactivity the spec says omitting it returns all available fields.

### measure v2 getactivity (16 fields)

All: `steps,distance,elevation,soft,moderate,intense,active,calories,totalcalories,hr_average,hr_min,hr_max,hr_zone_0,hr_zone_1,hr_zone_2,hr_zone_3`

| Field | Description |
|---|---|
| `steps` | Number of steps. |
| `distance` | Distance travelled (in meters). |
| `elevation` | Number of floors climbed. |
| `soft` | Duration of soft activities (in seconds). |
| `moderate` | Duration of moderate activities (in seconds). |
| `intense` | Duration of intense activities (in seconds). |
| `active` | Sum of intense and moderate activity durations (in seconds). |
| `calories` | Active calories burned (in Kcal). Calculated by mixing fine granularity calories estimation, workouts estimated calories and calories manually set by the user. |
| `totalcalories` | Total calories burned (in Kcal). Obtained by adding active calories (see `calories`) and passive calories. |
| `hr_average` | Average heart rate. (beats per minute). |
| `hr_min` | Minimal heart rate (beats per minute). |
| `hr_max` | Maximal heart rate (beats per minute).. |
| `hr_zone_0` | Duration in seconds when heart rate was in a light zone (cf. Glossary). |
| `hr_zone_1` | Duration in seconds when heart rate was in a moderate zone (cf. Glossary). |
| `hr_zone_2` | Duration in seconds when heart rate was in an intense zone (cf. Glossary). |
| `hr_zone_3` | Duration in seconds when heart rate was in maximal zone (cf. Glossary). |

### measure v2 getintradayactivity (15 fields)

All: `steps,elevation,calories,distance,stroke,pool_lap,duration,heart_rate,spo2_auto,rmssd,sdnn1,hrv_quality,core_body_temperature,rr,chest_movement_rate`

| Field | Description |
|---|---|
| `steps` | Number of steps. |
| `elevation` | Number of floors climbed. |
| `calories` | Estimation of active calories burned (in Kcal). |
| `distance` | Distance travelled (in meters). |
| `stroke` | Number of strokes performed. |
| `pool_lap` | Number of pool_lap performed. |
| `duration` | Duration of the activity (in seconds). |
| `heart_rate` | Measured heart rate. |
| `spo2_auto` | SpO2 measurement automatically tracked by a device tracker |
| `rmssd` | Heart rate variability - Root mean square of the successive differences over "a few seconds" (in miliseconds). |
| `sdnn1` | Heart rate variability - Standard deviation of the NN over 1 minute (in miliseconds). |
| `hrv_quality` | Heart rate variability - quality score. |
| `core_body_temperature` | The core body temperature |
| `rr` | Respiration Rate (breaths per minute). |
| `chest_movement_rate` | Chest movement rate (events per minute). |

### measure v2 getworkouts (25 fields)

All: `calories,intensity,manual_intensity,manual_distance,manual_calories,hr_average,hr_min,hr_max,hr_zone_0,hr_zone_1,hr_zone_2,hr_zone_3,pause_duration,algo_pause_duration,spo2_average,core_body_temperature_avg,core_body_temperature_min,core_body_temperature_max,core_body_temperature_status,steps,distance,elevation,pool_laps,strokes,pool_length`

| Field | Description |
|---|---|
| `calories` | Active calories burned (in Kcal). |
| `intensity` | Intensity of the workout, from 0 to 100, as inputed by the user. If the user didn't manually give the intensity of his workout, the value will be 0. |
| `manual_intensity` | Intensity of the workout, from 0 to 100, entered by the user. If the user didn't manually give the intensity of his workout, the value will be 0. |
| `manual_distance` | Distance travelled manually entered by user (in meters). |
| `manual_calories` | Active calories burned manually entered by user (in Kcal). |
| `hr_average` | Average heart rate. (beats per minute). |
| `hr_min` | Minimal heart rate (beats per minute). |
| `hr_max` | Maximal heart rate (beats per minute).. |
| `hr_zone_0` | Duration in seconds when heart rate was in a light zone (cf. Glossary). |
| `hr_zone_1` | Duration in seconds when heart rate was in a moderate zone (cf. Glossary). |
| `hr_zone_2` | Duration in seconds when heart rate was in an intense zone (cf. Glossary). |
| `hr_zone_3` | Duration in seconds when heart rate was in maximal zone (cf. Glossary). |
| `pause_duration` | Total pause time in second filled by user |
| `algo_pause_duration` | Total pause time in seconds detected by Withings device (swim only) |
| `spo2_average` | Average percent of SpO2 percent value during a workout |
| `core_body_temperature_avg` | Average core body temperature (in celsius degrees). |
| `core_body_temperature_min` | Minimal core body temperature (in celsius degrees). |
| `core_body_temperature_max` | Maximal core body temperature (in celsius degrees). |
| `core_body_temperature_status` | Status of the temperature. *(Use 'data_fields' to request this data)* Value can be: 'unknown', 'usual' or 'elevated'. |
| `steps` | Number of steps. |
| `distance` | Distance travelled (in meters). |
| `elevation` | Number of floors climbed. |
| `pool_laps` | Number of pool laps. |
| `strokes` | Number of strokes. |
| `pool_length` | Length of the pool. |

### sleep v2 get (10 fields)

All: `hr,rr,snoring,sdnn_1,rmssd,hrv_quality,mvt_score,chest_movement_rate,withings_index,breathing_sounds`

| Field | Description |
|---|---|
| `hr` | Heart Rate (beats per minute). |
| `rr` | Respiration Rate (breaths per minute). |
| `snoring` | Total snoring time (seconds). |
| `sdnn_1` | Heart rate variability - Standard deviation of the NN over 1 minute (in miliseconds). |
| `rmssd` | Heart rate variability - Root mean square of the successive differences over "a few seconds" (in miliseconds). |
| `hrv_quality` | Heart rate variability - quality score. |
| `mvt_score` | Track the intensity of movement in bed on a minute-by-minute basis. The score ranges from 0 to 255, representing the intensity of movement. This metric is only available for Sleep Analyzer devices in the EU and prescription-based devices in the US (Sleep Rx). |
| `chest_movement_rate` | Chest movement rate (events per minute). |
| `withings_index` | Withings Sleep Rx (FDA Cleared) allows to estimate gaps in breathing sounds and to generate an index. This index corresponds to the number of breathing events per hour. Value Description 0-15 (events per hour on average) No/Mild 15-30 (events per hour on average) Moderate > 30 (events per hour on average) Severe Note: 5 hours of... |
| `breathing_sounds` | Total time when breathing sounds were tracked. (seconds) |

### sleep v2 getsummary (46 fields)

All: `total_timeinbed,total_sleep_time,asleepduration,lightsleepduration,remsleepduration,deepsleepduration,sleep_efficiency,sleep_latency,wakeup_latency,wakeupduration,wakeupcount,waso,nb_rem_episodes,breathing_disturbances_intensity,apnea_hypopnea_index,withings_index,durationtosleep,durationtowakeup,out_of_bed_count,hr_average,hr_min,hr_max,rr_average,rr_min,rr_max,breathing_quality_assessment,snoring,snoringepisodecount,sleep_score,night_events,mvt_score_avg,mvt_active_duration,rmssd_start_avg,rmssd_end_avg,chest_movement_rate_wellness_average,chest_movement_rate_wellness_min,chest_movement_rate_wellness_max,breathing_sounds,breathing_sounds_episode_count,chest_movement_rate_average,chest_movement_rate_min,chest_movement_rate_max,core_body_temperature_min,core_body_temperature_max,core_body_temperature_avg,core_body_temperature_status`

| Field | Description |
|---|---|
| `total_timeinbed` | Total time spent in bed (seconds). |
| `total_sleep_time` | Total time spent asleep. Sum of light, deep and rem durations (seconds). |
| `asleepduration` | Duration of sleep when night comes from external source (seconds). Light, Deep and Rem sleep durations are null in this case. |
| `lightsleepduration` | Duration in state light sleep (seconds). |
| `remsleepduration` | Duration in state REM sleep (seconds). |
| `deepsleepduration` | Duration in state deep sleep (seconds). |
| `sleep_efficiency` | Ratio of the total sleep time over the time spent in bed. |
| `sleep_latency` | Time spent in bed before falling asleep (seconds). |
| `wakeup_latency` | Time spent in bed after waking up (seconds). |
| `wakeupduration` | Time spent awake (seconds). |
| `wakeupcount` | Number of times the user woke up while in bed. Does not include the number of times the user got out of bed. |
| `waso` | Time spent awake in bed after falling asleep for the 1st time during the night (seconds). |
| `nb_rem_episodes` | Count of the REM sleep phases. |
| `breathing_disturbances_intensity` | Intensity of breathing disturbances. Available for all Sleep and Sleep Analyzer devices (wellness metric). |
| `apnea_hypopnea_index` | Medical grade AHI. Average number of hypopnea and apnea episodes per hour, that occured during sleep time. Only available for devices purchased in Europe and Australia, with the sleep apnea detection feature activated. |
| `withings_index` | Withings Sleep Rx (FDA Cleared) allows to estimate gaps in breathing sounds and to generate an index. This index corresponds to the number of breathing events per hour. Value Description 0-15 (events per hour on average) No/Mild 15-30 (events per hour on average) Moderate > 30 (events per hour on average) Severe Note: 5 hours of... |
| `durationtosleep` | Time to sleep (seconds). (deprecated) |
| `durationtowakeup` | Time to wake up (seconds). (deprecated) |
| `out_of_bed_count` | Number of times the user got out of bed during the night. |
| `hr_average` | Average heart rate. (beats per minute). |
| `hr_min` | Minimal heart rate (beats per minute). |
| `hr_max` | Maximal heart rate (beats per minute).. |
| `rr_average` | Average respiration rate (breaths per minute). |
| `rr_min` | Minimal respiration rate (breaths per minute). |
| `rr_max` | Maximal respiration rate (breaths per minute). |
| `breathing_quality_assessment` | Intensity of breathing disturbances. Available for all Sleep and Sleep Analyzer devices (wellness metric). |
| `snoring` | Total snoring time (seconds). |
| `snoringepisodecount` | Numbers of snoring episodes of at least one minute. |
| `sleep_score` | Sleep score |
| `night_events` | Summary of sleep events that happened during the sleep activity. It is structured as a dictionary, where keys are the type of event, and the value is an array of time offsets in seconds. Within each array, the first offset is counted from the activity startdate, and every following offset is counted from the previous event of th... |
| `mvt_score_avg` | Track the average movement score in bed throughout the night. The score ranges from 0 to 255, representing the intensity of movement. This metric is only available for Sleep Analyzer devices in the EU and prescription-based devices in the US (Sleep Rx). |
| `mvt_active_duration` | Track the duration (in seconds) of movement in bed. Only available for Sleep Analyzer devices (EU) and devices under prescriptions in the US (Sleep Rx) |
| `rmssd_start_avg` | Heart rate variability - Start average |
| `rmssd_end_avg` | Heart rate variability - End average |
| `chest_movement_rate_wellness_average` | Average respiration rate (breaths per minute). |
| `chest_movement_rate_wellness_min` | Minimal respiration rate (breaths per minute). |
| `chest_movement_rate_wellness_max` | Maximal respiration rate (breaths per minute). |
| `breathing_sounds` | Total time when breathing sounds were tracked. (seconds) |
| `breathing_sounds_episode_count` | Numbers of breathing sounds episodes of at least one minute. |
| `chest_movement_rate_average` | Average chest movement rate (events per minute). |
| `chest_movement_rate_min` | Minimal chest movement rate (events per minute). |
| `chest_movement_rate_max` | Maximal chest movement rate (events per minute). |
| `core_body_temperature_min` | Minimal core body temperature (in celsius degrees). |
| `core_body_temperature_max` | Maximal core body temperature (in celsius degrees). |
| `core_body_temperature_avg` | Average core body temperature (in celsius degrees). |
| `core_body_temperature_status` | Status of the temperature. *(Use 'data_fields' to request this data)* Value can be: 'unknown', 'usual' or 'elevated'. |

Naming traps: intraday uses `sdnn1`, `heart_rate`, `stroke`, `pool_lap`; sleep get uses `sdnn_1`, `hr`; workouts use `strokes`, `pool_laps`. Workouts: `steps`, `distance`, `elevation` are not available for Swimming; `pool_laps`, `strokes`, `pool_length` only for Swimming; nothing for Multi-sport and Breathing exercises.

`night_events` (sleep getsummary) is `{ "<event type>": [offsets in seconds] }`; the first offset is relative to the summary `startdate`, each following offset is relative to the previous event of the same type. Event types: 1 got in bed, 2 fell asleep, 3 woke up, 4 got out of bed, 5 start of manually entered asleep period, 6 start of manually entered awake period.

## 11. Workout categories (`getworkouts` `series[].category`)

| id | Workout | id | Workout | id | Workout |
|---|---|---|---|---|---|
| 1 | Walk | 2 | Run | 3 | Hiking |
| 4 | Skating | 5 | BMX | 6 | Bicycling |
| 7 | Swimming | 8 | Surfing | 9 | Kitesurfing |
| 10 | Windsurfing | 11 | Bodyboard | 12 | Tennis |
| 13 | Table tennis | 14 | Squash | 15 | Badminton |
| 16 | Lift weights | 17 | Fitness | 18 | Elliptical |
| 19 | Pilates | 20 | Basket-ball | 21 | Soccer |
| 22 | Football | 23 | Rugby | 24 | Volley-ball |
| 25 | Waterpolo | 26 | Horse riding | 27 | Golf |
| 28 | Yoga | 29 | Dancing | 30 | Boxing |
| 31 | Fencing | 32 | Wrestling | 33 | Martial arts |
| 34 | Skiing | 35 | Snowboarding | 36 | Other |
| 128 | No activity | 187 | Rowing | 188 | Zumba |
| 191 | Baseball | 192 | Handball | 193 | Hockey |
| 194 | Ice hockey | 195 | Climbing | 196 | Ice skating |
| 272 | Multi-sport | 306 | Indoor walk | 307 | Indoor running |
| 308 | Indoor cycling | 455 | Standup Paddleboarding | 456 | Padel |
| 457 | Gaming | 490 | Beach volleyball | 491 | Stair Stepper |
| 492 | Skateboarding | 493 | Parkour | 494 | Kayaking |
| 495 | Canoeing | 496 | Sailing | 497 | Fishing |
| 498 | Trail Running | 499 | Snowshoeing | 500 | Paintball |
| 501 | Archery | 502 | Scuba Diving | 503 | Baseball Training |
| 504 | Biathlon | 505 | Bocce | 506 | Pétanque |
| 507 | Paragliding | 508 | Frisbee | 509 | Skydiving |
| 510 | Pickleball | 511 | Cornhole | 512 | Dodgeball |
| 513 | Ultimate | 514 | Teqball | 515 | Pushing a Wheelchair (Running Pace) |
| 516 | Pushing a Wheelchair (Walking Pace) | 517 | Athletics | 518 | Track Cycling |
| 519 | Pentathlon | 520 | Sport Shooting | 521 | Triathlon |
| 522 | Diving | 523 | Mountain Biking | 524 | Gravel Biking |
| 525 | E-Biking | 526 | E-Mountain Biking | 527 | Handcycling |
| 528 | Velomobile | 529 | Backcountry Skiing | 530 | Nordic Skiing |
| 531 | Roller Skiing | 532 | Racquetball | 534 | Hip Hop |
| 535 | Muaythai | 536 | Taekwondo | 537 | Judo |
| 538 | Trampoline | 539 | Standing Frame | 540 | Seated Strenght |
| 541 | Seated Cardio | 542 | Walk With Walker | 543 | Walk With Cane |
| 544 | Breaking | 545 | Chores | 546 | Crossfit |
| 547 | Spinclass | 548 | Cricket | 549 | Flamenco Dancing |
| 550 | HIIT | 551 | Meditation | 552 | Stretching |
| 553 | Yard Work Gardening | 554 | Cleaning | 555 | Public Speaking |
| 556 | Spikeball | 557 | Lacrosse | 558 | Baby Wearing |
| 559 | Dog Walking | 560 | Breathing excercises | 561 | Balance Drills |
| 562 | Pushing a Stroller | 563 | Toddler Wearing | 564 | Bowling |
| 565 | Lasertag | 566 | Nordic Walking | 567 | Sumo Wrestling |
| 568 | Cooking | 569 | Match Day | 570 | Jump Rope |
| 571 | Calisthenics | 572 | Barre | 573 | Aqua Aerobics |
| 574 | Gymnastics | 575 | Aerobics | 576 | Cheerleading |
| 577 | Tai Chi | 578 | Qigong | 579 | Sauna |
| 580 | Cold Plunge | 581 | Karate | 582 | Kickboxing |
| 583 | Netball | 584 | Softball | 585 | Futsal |
| 586 | Darts | 587 | Billiards | 588 | Mountaineering |
| 589 | Bouldering | 590 | Disc Golf | 591 | Wakeboarding |
| 592 | Water Skiing | 593 | Hunting | 594 | Rucking |
| 595 | Indoor Rowing | 596 | Resistance Band Training | 597 | Australian Rules Football |

159 categories in the spec.

## 12. Sleep values

`sleep get` `series[].state`:

| state | Meaning |
|---|---|
| 0 | Sleep state awake |
| 1 | Sleep state light |
| 2 | Sleep state deep |
| 3 | Sleep state rem |
| 4 | Sleep manual |
| 5 | Sleep unspecified |
| 15 | Sleep out of bed (require a specific plan, contact-us) |

`model` at the top of `sleep get` and in `getsummary` series: `16` tracker (watch), `32` Sleep Monitor (under-mattress). `withings_index` / AHI severity: 0-15 events/h no/mild, 15-30 moderate, >30 severe (needs 5 h of sleep).

Heart: `heart list` `ecg.afib`: 0 Negative, 1 Positive, 2 Inconclusive. `ecg.afib_details`: -1 Not processed, 0 Negative, 1 Positive, 2 Inconclusive, 5 Noise, 6 Low Heart Rate, 7 High Heart Rate, 9 Negative normal HR, 10 Negative high HR, 11 Positive normal HR, 12 Positive high HR, 13 No Diagnosis calculated. Heart `model`: 44 BPM Core, 91 Move ECG (ScanWatch not enumerated in the spec table). Stetho `model`: 71 BeamO, 44 BPM Core.

## 13. Devices: types, models, plan-gated data

`user getdevice` `devices[].type` values: Scale, Babyphone, Blood Pressure Monitor, Activity Tracker, Sleep Monitor, Smart Connected Thermometer, Gateway, Smart Meter, HealthKit Apple, HealthKit Google, HealthKit Huawei, Lingo, Fluid Analyzer. `battery`: `high` (>75%), `medium` (>30%), `low`.

`model` (string) / `model_id` (integer) used by getmeas, getactivity (`modelid`), getintradayactivity, getdevice:

| model_id | model | Device type |
|---|---|---|
| 1 | Withings WBS01 | Scale |
| 2 | WS30 | Scale |
| 3 | Kid Scale | Scale |
| 4 | Smart Body Analyzer | Scale |
| 5 | Body+ | Scale |
| 6 | Body Cardio | Scale |
| 7 | Body | Scale |
| 9 | Body Pro | Scale |
| 10 | Body Scan | Scale |
| 11 | WBS10 | Scale |
| 12 | WBS11 | Scale |
| 17 | Body Pro 2 | Scale |
| 18 | Body Comp | Scale |
| 21 | Smart Baby Monitor | Babyphone |
| 22 | Withings Home | Babyphone |
| 41 | Withings Blood Pressure Monitor V1 | Blood Pressure Monitor |
| 42 | Withings Blood Pressure Monitor V2 | Blood Pressure Monitor |
| 43 | Withings Blood Pressure Monitor V3 | Blood Pressure Monitor |
| 44 | BPM Core | Blood Pressure Monitor |
| 45 | BPM Connect | Blood Pressure Monitor |
| 46 | BPM Connect Pro | Blood Pressure Monitor |
| 47 | BPM Pro 2 | Blood Pressure Monitor |
| 48 | BPM Vision | Blood Pressure Monitor |
| 49 | WPM09 | Blood Pressure Monitor |
| 51 | Pulse | Activity Tracker |
| 52 | Activite | Activity Tracker |
| 53 | Activite (Pop, Steel) | Activity Tracker |
| 54 | Withings Go | Activity Tracker |
| 55 | Activite Steel HR | Activity Tracker |
| 58 | Pulse HR | Activity Tracker |
| 59 | Activite Steel HR Sport Edition | Activity Tracker |
| 60 | Aura Dock | Sleep Monitor |
| 61 | Aura Sensor | Sleep Monitor |
| 63 | Aura Sensor V2 | Sleep Monitor |
| 70 | Thermo | Smart Connected Thermometer |
| 71 | BeamO | Smart Connected Thermometer |
| 90 | Move | Activity Tracker |
| 91 | Move ECG | Activity Tracker |
| 92 | Move ECG | Activity Tracker |
| 93 | ScanWatch | Activity Tracker |
| 94 | ScanWatch 2 | Activity Tracker |
| 95 | ScanWatch Light | Activity Tracker |
| 100 | WUP01 | Gateway |
| 102 | WPA02 | Fluid Analyzer |
| 1051 | iOS step tracker | HealthKit Apple |
| 1052 | iOS step tracker | HealthKit Apple |
| 1053 | Android step tracker | HealthKit Google |
| 1054 | Android step tracker | HealthKit Google |
| 1055 | GoogleFit tracker | HealthKit Google |
| 1056 | Samsung Health tracker | HealthKit Google |
| 1057 | HealthKit step iPhone tracker | HealthKit Apple |
| 1058 | HealthKit step Apple Watch tracker | HealthKit Apple |
| 1059 | HealthKit other step tracker | HealthKit Apple |
| 1060 | Google Health Connect | HealthKit Google |
| 1061 | iGlucose Plus | Smart Meter |
| 1062 | Huawei tracker | HealthKit Huawei |
| 1063 | Lingo Sensor | Lingo |
| 1065 | iGlucose Essential | Smart Meter |
| 1066 | iPulse OX | Smart Meter |

`getworkouts` `series[].model` uses its own integer table:

| model | Source |
|---|---|
| 1 | Withings WBS01, type: 1 |
| 2 | Withings WBS03, type: 1 |
| 3 | Kid Scale, type: 1 |
| 4 | Withings WBS02, type: 1 |
| 5 | Body+, type: 1 |
| 6 | Body Cardio, type: 1 |
| 7 | Body, type: 1 |
| 13 | Body+, type: 1 |
| 21 | Smart Baby Monitor, type: 2 |
| 22 | Withings Home, type: 2 |
| 41 | Withings Blood Pressure V1, type: 4 |
| 42 | Withings Blood Pressure V2, type: 4 |
| 43 | Withings Blood Pressure V3, type: 4 |
| 44 | BPM Core, type: 4 |
| 45 | BPM Connect, type: 4 |
| 49 | Withings WPM09 |
| 51 | Pulse, type: 16 |
| 52 | Activite, type: 16 |
| 53 | Activite (Pop, Steel), type: 16 |
| 54 | Withings Go, type: 16 |
| 55 | Activite Steel HR, type: 16 |
| 58 | Pulse HR, type: 16 |
| 59 | Activite Steel HR Sport Edition, type: 16 |
| 60 | Aura dock, type: 32 |
| 61 | Aura sensor, type: 32 |
| 62 | Aura dock, type: 32 |
| 63 | Sleep sensor, type: 32 |
| 70 | Thermo, type: 64 |
| 91 | Move ECG |
| 92 | Move ECG |
| 1051 | iOS step tracker, type 16 |
| 1052 | iOS step tracker, type 16 |
| 1053 | Android step tracker, type 16 |
| 1054 | Android step tracker, type 16 |
| 1055 | GoogleFit tracker, type 16 |
| 1056 | Samsung Health tracker, type 16 |
| 1057 | HealthKit step iPhone tracker, type 16 |
| 1058 | HealthKit step Apple Watch tracker, type 16 |
| 1059 | HealthKit other step tracker, type 16 |
| 1060 | Google Health Connect, type 16 |
| 1062 | Huawei tracker, type 16 |
| 1063 | Lingo Sensor, type 1007 |
| 1064 | Health Assistant |

Plan gating of data (guide: data-api/all-available-health-data; "advanced" = requires the Advanced Biomarkers plan):

| Data | Where | Availability |
|---|---|---|
| Weight, fat mass, fat free mass, muscle, bone, water (1, 8, 5, 76, 88, 77), standing heart rate (11) | getmeas | standard |
| Segmental FFM/FM/muscle (173, 174, 175), intra/extracellular water (169, 168), PWV (91), vascular age (155), visceral fat (170), BMR (226), NRS (196), NHS (167) | getmeas | advanced |
| Blood pressure (9, 10), heart rate (11), manual SpO2 (54), body temperature (71), U-Scan urine (147, 148, 151, 204, 205, 248, 249, 251) | getmeas | standard |
| Skin temperature (73), VO2 max (123), ECG intervals (135-138), AFib PPG (139), AFib ECG (130; standard on BeamO) | getmeas | advanced |
| steps, distance, calories, totalcalories, soft/moderate/intense/active, workouts, heart_rate | getactivity / getintradayactivity / getworkouts | standard |
| rmssd, sdnn1, hrv_quality, spo2_auto, core_body_temperature, rr | getintradayactivity | advanced |
| sleep durations, efficiency, latency, wakeup counts, out_of_bed_count, sleep hr (watches) | sleep getsummary / sleep get | standard |
| sleep_score, snoring, breathing_quality_assessment, apnea_hypopnea_index, withings_index, breathing_sounds, mvt_score, chest_movement_rate, core_body_temperature_*, overnight HRV, hr/rr from sleep sensors | sleep getsummary / sleep get | advanced |
| ECG signal, stethoscope signal | heart list/get, stetho list/get | advanced |

Region gating also applies (e.g. AHI only for devices bought in Europe/Australia; Sleep Rx metrics US only).

## 14. Notifications (`notify`), `appli` categories

Subscribe per user and per `appli` with `POST https://wbsapi.withings.net/notify` `action=subscribe`, `callbackurl`, `appli`, optional `comment` and the user's bearer token. Withings then POSTs `application/x-www-form-urlencoded` payloads to the callback; the handler must answer 2xx within a few seconds and then pull data.

| appli | Scope | Event | Payload fields | Fetch with |
|---|---|---|---|---|
| 1 | user.metrics | Weight and body composition (types 1, 5, 6, 8, 71, 73, 76, 77, 88, 91) | userid, appli, startdate, enddate | measure getmeas |
| 2 | user.metrics | Temperature (12, 71, 73) | userid, appli, startdate, enddate | measure getmeas |
| 4 | user.metrics | Blood pressure and heart rate (9, 10, 11, 54) | userid, appli, startdate, enddate | measure getmeas |
| 16 | user.activity | Activity: steps, distance, calories, intensity, workouts | userid, appli, date (YYYY-MM-DD) | getactivity / getintradayactivity / getworkouts |
| 44 | user.activity | Sleep summary available | userid, appli, startdate, enddate | sleep get / getsummary |
| 46 | user.info | User profile change | userid, appli, action (delete \| unlink \| update) | none |
| 50 | user.sleepevents | Bed in (Sleep sensor) | userid, appli, date (epoch), deviceid | none |
| 51 | user.sleepevents | Bed out | userid, appli, date (epoch), deviceid | none |
| 52 | user.sleepevents | Sleep sensor inflated | userid, appli, date (epoch), deviceid | none |
| 53 | - (signed, partner) | Unassociated cellular device set up (NO_ACCOUNT_ASSOCIATED) | appli, mac | user activate / link |
| 54 | user.metrics | ECG measurement | userid, appli, startdate, enddate | heart list |
| 55 | user.metrics | ECG measurement failed | userid, appli, date (epoch), deviceid | none |
| 58 | user.metrics | Blood glucose, Smart Meter (182) | userid, appli, startdate, enddate | measure getmeas |
| 60 | "user.data" (as printed; partner) | Survey answered | userid, appli, startdate, enddate | answers get |
| 61 | user.metrics | Stethoscope recording | userid, appli, startdate, enddate | guide says getmeas (stetho list is the signal source) |
| 62 | user.metrics | Heart Rate Variability | userid, appli, startdate, enddate | guide says getmeas |
| 63 | user.metrics | U-Scan urine biomarkers (147, 148, 151, 204, 205, 248, 249, 251) | userid, appli, startdate, enddate | measure getmeas |
| 64 | user.metrics | SpO2 and pulse, Smart Meter oximeter (302, 303) | userid, appli, startdate, enddate | measure getmeas |
| 98 | user.sleepevents | Bed occupied, 10-min poll (Live Sync contract) | userid, appli, startdate, enddate | none |
| 99 | user.sleepevents | Bed empty, 10-min poll (Live Sync contract) | userid, appli, startdate, enddate | none |
| 100 | user.sleepevents | Bed in/out, 10-min poll (Live Sync contract) | userid, appli, startdate, enddate | none |

Source: guide data-api/notifications/notification-content (it prints the scope of 16 and 44 as "users.activity"). `appli` ids are a separate namespace from `meastype` ids. llms.md lists a different mapping (4 = Sleep, 16 = Blood pressure, 44 = ECG, 46 = Activity, 54 = AFib): it contradicts the guide; ignore it.

Callback URL requirements (guide: notification-subscribe): HTTPS only; a domain name (no IP, no localhost); port 80 or 443; max 255 characters; must answer an HTTP `HEAD` with 2xx (Withings checks before registering). URLs that do not comply keep the app in restricted mode (10 linked users).

Delivery: retried at T+0, +10 s, +1 min, +1 h, +4 h (2 HTTP attempts each, 10 total) when the endpoint does not return HTTP < 400; 4 failed notifications in a row trigger warning emails; 20 days of failures auto-cancel the subscription; missed notifications are never redelivered (backfill with `lastupdate`). Typical delay under 2 minutes, no SLA. Source IP ranges: `dig +short TXT ipblock-notify.withings.net`. `oauth2 revoke` removes the user's subscriptions. `notify get` assumes `appli=1` when omitted. A CLI cannot receive webhooks itself; it can only manage subscriptions for a server the user owns.

## 15. Partner parameter models (for completeness)

Special parameter types in the spec and how to encode them (all as form fields):

| Spec type | Encoding |
|---|---|
| `integer`, `rawint32`, `id16`, `id32`, `id64`, `id64n`, `id32m64` | decimal integer string (ids can exceed 32 bits: use int64) |
| `boolean` | boolean form value; exact accepted literals (true/false vs 1/0) are not documented (**UNVERIFIED**) |
| `pgboolean` | `t` / `f` (spec: "Enable advanced features if set to 't'") |
| `list of integers` | comma-separated: `1,4,12` |
| `json`, `json_string`, `json_array`, `array of ...` | JSON text in a single form field, e.g. `mac_addresses=["00:24:e4:xx:xx:xx"]`, `redirect_uris=["https://..."]` |
| `macaddress` | `00:24:e4:xx:xx:xx` (JSON array of them for `mac_addresses`) |
| `email`, `timezone`, `partner_redirect_uri` | plain strings (IANA tz name such as `Europe/Paris`) |

- `unit_pref`: JSON `{"weight":1|2|14,"height":6|7,"distance":6|8,"temperature":11|13}` (weight 1 kg, 2 lb, 14 st/lb; height 6 m, 7 in; distance 6 km, 8 yd; temperature 11 Celsius, 13 Fahrenheit).
- `measures`: JSON array with exactly a height (`type` 4) and a weight (`type` 1) object `{value, unit, type}` in meters / kilograms (weight 1-600 kg, height 0.1-3 m).
- `goals`: JSON `{"steps": int, "sleep": seconds, "weight": {"value": int, "unit": int}}`.
- `order`: JSON array (max 10) of `{customer_ref_id (unique), address: {name, company_name?, email, telephone?, address1, address2?, city, zip, state?, country (ISO2)}, products: [{quantity, ean | partner_ref}], force_address?}`.
- Order `status`: CREATED, ADDRESS VERIFICATION, ADDRESS ERROR, VERIFIED, PROCESSING, FAILED, OPEN, SHIPPED, TRASHED, BACKHOLD. `parcel_status`: pending, info_received, in_transit, failed_attempt, exception, delayed, pickup, delivered, return, expired. `testmode`: 1 SHIPPED, 2 TRASHED, 3 FAILED, 4 BACKHOLD sequence.
- `shortname`: must match `/^[a-zA-Z0-9]{3}$/`. Some scales show it on their screen; other scales and the blood pressure monitors show `firstname`. `gender`: 0 man, 1 woman. `preflang`: e.g. en_EN, en_US, de_DE, es_ES, fr_FR, it_IT, ja_JA, ko_KR, nl_NL, pt_PT, ru_RU, zh_CN.

## 16. Gotchas for an agent or CLI calling this API

1. HTTP 200 does not mean success. Check `status == 0`; read the top-level `error` string on failure.
2. URL prefixes are inconsistent: `/measure` (getmeas only) and `/notify` have no `/v2/`; everything else does. A wrong prefix returns `status` 2554 "Not implemented", e.g. `/v2/notify`, `/user`, `/oauth2` (observed). The vendor home-page sample and llms.md show wrong URLs (`/v2/measure` for getmeas, `/v2/order` for createuserorder); follow the spec.
3. Several actions share one name across services (`get`, `list`, `update`, `delete`, `activate`, `revoke`, `listusers`): the registry key must be service path + action.
4. The authorization code expires after 30 seconds; exchange it inside the redirect handler.
5. Refresh tokens rotate on every refresh; the old one dies after 8 hours or when the new access token is first used. Persist atomically, and never refresh concurrently from two processes.
6. Scopes are comma-separated in the authorize URL and in the token response.
7. No PKCE and no public client: the user must provide their own client_id/client_secret from the developer dashboard.
8. `data_fields` must be sent explicitly on getactivity, getworkouts, sleep get and sleep getsummary or most metrics are missing. Field names differ between endpoints (`sdnn1` vs `sdnn_1`, `heart_rate` vs `hr`, `modelid` vs `model_id`).
9. Two date dialects: epoch seconds (`startdate`/`enddate`/`lastupdate`) vs `YYYY-MM-DD` (`startdateymd`/`enddateymd`). `lastupdate` is mutually exclusive with the range parameters. The spec marks mutually exclusive parameters all as "required": do not generate required-flag validation from the raw spec (endpoints.json keeps the raw flag as `spec_required` and the usable one as `required` + `param_one_of`).
10. getintradayactivity and sleep get silently truncate to the first 24 h after `startdate`; loop day by day. Intraday `series` is an object keyed by epoch-second strings, not an array; sleep get per-field values are also `{epoch: value}` maps.
11. `more` is 0/1 on getmeas and true/false elsewhere. sleep getsummary returns more/offset but does not document the `offset` input.
12. Measure values need `value * 10^unit`; use decimal arithmetic or keep both raw fields in JSON output. meastype 130 is an enum code, not a quantity.
13. There is no user-profile endpoint for public apps (`user get` is signature + partner only). Identity = `userid` from the token response.
14. Revoke needs `userid` plus a nonce/signature, not the token; nonces are single use, valid 30 minutes.
15. Many biomarkers (ECG, AFib, HRV, SpO2 auto, vascular age, sleep score, AHI, segmental body composition...) are plan-gated ("Advanced Biomarkers") and region-gated; an empty result is not necessarily a bug. From October 12, 2026 newly created Withings accounts need Withings+ to share data with free-plan apps.
16. Free plan: 100 active users (10 with a localhost callback URL), 120 requests/minute per application (status 601 when exceeded).
17. Data only appears after the device syncs with Withings servers (app or cellular); "no data" right after a measurement is normal.
18. Write/destructive actions exist even among bearer endpoints: notify subscribe/update/revoke, measure v2 confirmuser, user link/unlink, rawdata activate/deactivate; and among partner actions: orders, user activate (starts invoicing), device endpartnerprogram (terminates a SIM), oauth2 revoke/createclient. Gate them behind explicit confirmation.
19. `dropshipment getorderstatus` is deprecated only in prose (no OpenAPI flag); use `order getdetail`.
20. Spec quality issues to tolerate: copy-pasted field descriptions (nudge campaign dates described as "sleep data"), `oauth2 listusers` response without a list key, `sleep get` `series` typed as object, `rawdata` guide link 404, `hash_deviceid` said to come from "User v2 - Get" (it is `getdevice`), parameter `in: query` although samples post a form body.
21. IDs (`grpid`, `signalid`, `userid`, nudge ids) can exceed 32 bits; `deviceid`/`hash_deviceid` are hex strings (a guide example even shows a numeric `deviceid`): decode ids as int64 or strings, tolerate both.

## 17. UNVERIFIED items (summary)

- Whether `http://localhost[:port][/path]` / `http://127.0.0.1` redirect URIs are accepted, and any port/path matching rule (docs only imply it via "restricted mode" and `localhost:3000` in snippets).
- PKCE support (undocumented; assumed absent).
- OAuth scope required by `rawdata` actions; whether `rawdata`, `measure v2 confirmuser`, `user link/unlink` return an error for non-contract apps.
- `sleep get` window limit: 24 h (operation text) vs 7 days (field text); real JSON type of `series` (array vs object).
- `offset` input on `sleep getsummary`.
- `oauth2 listusers` real response layout; `notify update` one-of rule; `notify revoke` default appli.
- Units of meastypes 135-138, 155, 227, 229; existence of meastype 140; meaning of the optional `signature` param on getmeas and `meastypes` param on sleep get.
- Individual status code meanings taken from llms.md; presence of a Retry-After header on 601; allowed clock skew for getnonce `timestamp`.
- Accepted literals for `boolean` params; encoding of "array of ..." params (assumed JSON); allowed `status` values for `device endpartnerprogram`.
- Nothing was called with real credentials: all response shapes come from the spec, not from live data.
