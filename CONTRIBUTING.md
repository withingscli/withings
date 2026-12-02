# Contributing to withings

Thanks for your interest in improving `withings`. This document covers the dev
workflow, PR expectations and the commit convention.

`withings` is an unofficial, community-built tool. It is not affiliated with
or endorsed by Withings.

## Prerequisites

- Go 1.27.3 or newer (the version in `go.mod`)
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

The binary lands at `./withings`.

## Before you open a PR

Run what CI runs:

```sh
make check      # go vet + gofmt check + go test -race
```

Also useful:

```sh
make vuln       # govulncheck
make help       # every target
```

A PR should:

- target a single logical change (a feature, a bugfix or a refactor, not a mix)
- include tests for any behaviour change
- pass `make check` locally
- update the docs when it changes a command, flag, error or MCP tool

## How the pieces fit

Read [docs/DESIGN.md](docs/DESIGN.md) first. The short version:

- `internal/withingsapi/data/endpoints.json` is the single source of truth:
  one entry per Withings operation. The `withings <service> <action>`
  commands, the `withings schema` manifest and the MCP tools are all generated
  from it. To add or change an endpoint, edit the registry, not three places.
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
- The error envelope fields and the `kind` to exit-code mapping.
- The `withings schema` shape, command paths and flag names.
- MCP tool names and argument names.

Never print a token, refresh token or client secret, and keep `--dry-run`
output redacted.

## Tests and data

Tests run against local fake servers; they must not call Withings. Never
commit real health data, user ids, tokens or client secrets, in fixtures,
docs or commit messages. Use made-up values and say so.

Examples in the docs are copied from the binary's real output. When a
response is shown, it comes from the binary talking to a fake server and is
labelled as illustrative. The tables in `docs/API-COVERAGE.md` and
`docs/MCP.md` are generated from `withings schema` and an MCP `tools/list`
call; regenerate them rather than editing rows by hand.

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
  output of `withings version`. Remove tokens and personal data first.
- **Feature**: open an issue describing the use case before writing code, so
  the design can be agreed. For a small addition (a flag, a schema field) a PR
  is fine.

## Code style

- Godoc comments on every exported identifier.
- Comments explain *why*: a non-obvious invariant, a workaround, a quirk of
  the Withings API. Descriptive names cover the *what*.
- No dead code, and no TODO comments without an issue link.

## Releases

Maintainers push a signed `vX.Y.Z` tag on `main`. The `release.yml` workflow
runs GoReleaser, which builds the archives, computes checksums, signs them
with cosign (keyless) and updates the Homebrew cask in
`withingscli/homebrew-withings`. `make snapshot` is the local dry run.

Version numbers follow [Semantic Versioning](https://semver.org/):

- `MAJOR`: breaking output-format, exit-code, flag or MCP tool changes
- `MINOR`: new backward-compatible commands, flags or tools
- `PATCH`: bugfixes and internal refactors

Before 1.0 the public contract is the `withings schema` output and the
exit-code table; breaking changes to those bump `MINOR`.

## Reporting security issues

Do **not** open a public issue. See [SECURITY.md](SECURITY.md).
