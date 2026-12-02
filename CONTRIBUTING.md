# Contributing to withings

Thanks for your interest in improving `wcli`. This document covers the dev
workflow, PR expectations and the commit convention.

`wcli` is an unofficial, community-built tool. It is not affiliated with
or endorsed by Withings.

## Prerequisites

- Go 1.27.4 or newer (the version in `go.mod`)
- `make`
- To run it against real data: a Withings account and your own developer app
  from <https://developer.withings.com> (see the README). Nothing in the test
  suite needs either.

## Setting up

```sh
git clone https://github.com/withingscli/withings.git
cd withings
make build
make test
```

The binary lands at `./wcli`.

## Before you open a PR

Run what CI runs:

```sh
make check      # go vet + gofmt check + race tests with the coverage floor and the comment guard
```

The tests never touch the network or a real account, but credential tests
would otherwise use your OS keyring; run them the way CI does, with the
encrypted-file store:

```sh
WITHINGS_KEYRING_BACKEND=file go test -race ./...
```

Also useful:

```sh
make cover      # race tests with a coverage profile; fails under COVERAGE_FLOOR
make vuln       # govulncheck
make help       # every target
```

A PR should:

- target a single logical change (a feature, a bugfix or a refactor, not a mix)
- include tests for any behaviour change, written before the change (see below)
- pass `make check` locally
- update the docs when it changes a command, flag, error or MCP tool

## How the pieces fit

Read [docs/DESIGN.md](docs/DESIGN.md) first. The short version:

- `internal/withingsapi/data/endpoints.json` is the single source of truth:
  one entry per Withings operation. The `wcli <service> <action>`
  commands, the `wcli schema` manifest and the MCP tools are all generated
  from it. To add or change an endpoint, edit the registry, not three places.
- An endpoint whose response contains a token, a client secret or an
  authorization code must carry `"returns_secrets": "<what it returns>"` in
  the registry. That one attribute keeps it out of the MCP server under every
  flag combination and adds the warning to its help and schema entry.
  `TestSecretReturningEndpointsAreNeverTools` fails if you forget.
- `internal/withingsapi/testdata/withings-openapi.yaml` is the unmodified
  vendor spec. `TestRegistryCoversVendorSpec` fails when the registry and the
  spec disagree, and `TestEveryEndpointHasACommand` fails when an endpoint has
  no command or a parameter has no flag.
- [docs/API-ENDPOINTS.md](docs/API-ENDPOINTS.md) records what is known about
  the API and where it came from. Mark anything you could not confirm as
  UNVERIFIED rather than guessing.

## The output contract

These are the public interface. Changing them is a breaking change:

- stdout is JSON only: one document, an NDJSON stream ending in a
  `{"type":"summary"}` line, or an error envelope. Human text goes to stderr.
  This includes `--help` (text on stderr, a JSON pointer on stdout),
  `--version`, panics and interrupts. The single exception is the hidden
  `wcli completion <shell>`, which prints a shell script.
- JSON is never HTML-escaped: use `output.JSON`/`output.PrettyJSON`, or an
  encoder with `SetEscapeHTML(false)`, not bare `json.Marshal`, for anything
  that reaches stdout or an MCP result.
- The error envelope fields and the `kind` to exit-code mapping.
- The `wcli schema` shape, command paths and flag names.
- MCP tool names and argument names.

Never print a token, refresh token or client secret, and keep `--dry-run`
output redacted. Nothing that carries one may become an MCP tool result. MCP
tool and argument descriptions are read by a model that has no CLI: they must
not refer to flags such as `--all`.

## Tests and data

Tests run against local fake servers; they must not call Withings. Never
commit real health data, user ids, tokens or client secrets, in fixtures,
docs or commit messages. Use made-up values and say so.

`internal/withingsapi/data/devices.json` lists what every Withings device
records. A new device, reading or decoded command goes there and in
`docs/DEVICE-READINGS.md` first, and
`TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand`
must pass: every reading reachable through a decoded command and named. An
exception is written into that test with its reason.

Examples in the docs are copied from the binary's real output. When a
response is shown, it comes from the binary talking to a fake server and is
labelled as illustrative. The tables in `docs/API-COVERAGE.md` and
`docs/MCP.md` are generated from `wcli schema` and an MCP `tools/list`
call for each flag combination; regenerate them rather than editing rows by
hand. A fake server only needs `WITHINGS_API_BASE=http://127.0.0.1:<port>`
and `WITHINGS_TOKEN=anything` (`WITHINGS_AUTHORIZE_URL` overrides the consent
URL); both overrides must be https except on localhost.

## Commit messages

This repo follows [Conventional Commits](https://www.conventionalcommits.org/).
GoReleaser builds release notes from the commit log, so the prefix matters:

| Prefix      | Use for                                |
|-------------|----------------------------------------|
| `feat:`     | new user-visible behaviour             |
| `fix:`      | bug fix                                |
| `docs:`     | documentation only                     |
| `refactor:` | internal change, no user-visible diff  |
| `test:`     | test-only change                       |
| `ci:`       | GitHub Actions / release pipeline      |
| `chore:`    | everything else (deps, scripts, etc.)  |
| `deps:`     | dependency bump                        |

Breaking changes use `feat!:` or `fix!:` and include a `BREAKING CHANGE:`
footer. Add user-visible changes to `CHANGELOG.md` under `[Unreleased]`.

## Proposing a change

- **Bug**: open an issue with the command you ran, the JSON it printed and the
  output of `wcli version`. Remove tokens and personal data first.
- **Feature**: open an issue describing the use case before writing code, so
  the design can be agreed. For a small addition (a flag, a schema field) a PR
  is fine.

## Test first

[CLAUDE.md](CLAUDE.md) is the rulebook; this is the short form.

- Write the test for the behaviour you want, run it, and watch it fail for
  the reason you expect. Then write the least code that makes it pass, and
  clean up with the tests green.
- A bug fix starts with a regression test that reproduces the bug.
- Name tests after the behaviour, in plain words
  (`TestRefreshPersistsRotatedTokenBeforeUse`). The name is where the
  explanation lives.
- Tests never touch the network or a real keyring. The `cliauth` tests swap
  in go-keyring's in-memory keyring for the whole package; everything else
  uses `WITHINGS_KEYRING_BACKEND=file` and a temporary config directory.
- Coverage must not drop. `make cover` fails when total statement coverage is
  under `COVERAGE_FLOOR` in the `Makefile`. When you raise coverage, raise the
  floor to one point under the new total. Do not write assertion-free tests
  to reach a number.
- In the PR description, say which tests you wrote first and paste the
  failing run, then the passing run.

## Code style: no comments

- Do not write comments in Go, shell, YAML, JSON, the `Makefile` or Ruby: no
  doc comments, no line comments, no TODOs, no commented-out code.
  `TestRepositoryHasNoComments` (in `internal/repolint`, part of
  `go test ./...`) fails with `file:line` for each one.
- Say it with names, small functions, named constants and test names. A
  magic number gets a constant; a step that needed a comment gets a function.
- The *why* still has to be written down: a non-obvious invariant, a
  workaround, a quirk of the Withings API. It goes in
  [docs/DESIGN.md](docs/DESIGN.md) ("Rationale"), in
  [docs/RELEASING.md](docs/RELEASING.md) for the release pipeline, or in
  [docs/API-ENDPOINTS.md](docs/API-ENDPOINTS.md) for API facts. Update the
  docs in the same change as the code.
- What may still look like a comment is what a tool parses: Go directives
  (`//go:build`, `//go:embed`, `//go:generate`, `//nolint`, `//lint:ignore`),
  `// Output:` in example tests, the generated-code marker, shebang lines,
  the version tag after a pinned action SHA, and `## description` on
  `Makefile` targets. DESIGN.md lists exactly what the guard accepts.
- No dead code.

## Releases

Maintainers push a signed `vX.Y.Z` tag on `main`. The `release.yml` workflow
runs GoReleaser, which builds the archives, computes checksums, signs them
with cosign (keyless) and updates the Homebrew cask in
`withingscli/homebrew-withings`. `make snapshot` is the local dry run.
[docs/RELEASING.md](docs/RELEASING.md) has the whole pipeline: the secrets it
needs, the SBOM and signature gate, and how to cut the first release from a
laptop.

Version numbers follow [Semantic Versioning](https://semver.org/):

- `MAJOR`: breaking output-format, exit-code, flag or MCP tool changes
- `MINOR`: new backward-compatible commands, flags or tools
- `PATCH`: bugfixes and internal refactors

Before 1.0 the public contract is the `wcli schema` output and the
exit-code table; breaking changes to those bump `MINOR`.

## Reporting security issues

Do **not** open a public issue. See [SECURITY.md](SECURITY.md).
