# withings

Agent-first Go CLI and MCP server for the Withings Health Data API. Binary
`wcli`, module `github.com/withingscli/withings`.

This file is the rulebook for any agent or person changing this repo.
`AGENTS.md` is something else: the manual for an agent *driving* the built
CLI. Design and API facts live in `docs/DESIGN.md` and `docs/API-ENDPOINTS.md`.

## Rule 1: test-driven development, always

All Go code in this repo is written test-first. No exceptions for "small"
changes.

1. **Red.** Write the test for the behaviour you want. Run it. Watch it fail
   for the reason you expect. A test you never saw fail proves nothing.
2. **Green.** Write the least production code that makes it pass.
3. **Refactor.** Clean up with the tests green. Re-run after every step.

- No production code without a failing test that demanded it.
- Every bug fix starts with a regression test that reproduces the bug and
  fails before the fix.
- New endpoint, flag, error reason or MCP tool: the test comes first,
  including the registry coverage test against
  `internal/withingsapi/testdata/withings-openapi.yaml`.
- Tests never touch the network or a real keyring. Use `httptest`, the strict
  fake in `cmd/wcli/e2e_test.go`, `WITHINGS_API_BASE`,
  `WITHINGS_AUTHORIZE_URL` and `WITHINGS_KEYRING_BACKEND=file`.
- Test names state the behaviour in plain words
  (`TestRefreshPersistsRotatedTokenBeforeUse`), because names are where the
  explanation lives. See rule 2.
- Coverage must not drop. `make cover` enforces the floor
  (`COVERAGE_FLOOR` in the `Makefile`, one point under the measured total;
  raise it when coverage rises, never lower it).
- In your hand-back, say which tests you wrote first and show the failing
  run, then the passing run.

## Rule 2: no comments in code

Do not write comments in any hand-written file: Go, shell, YAML, JSON/JSONC,
Makefile, Ruby. Not line comments, not block comments, not doc comments, not
TODOs, not commented-out code.

Say it with names, small functions, types and tests instead. If something
needs prose, it goes in documentation: `README.md`, `AGENTS.md`,
`CHANGELOG.md`, `CONTRIBUTING.md`, or `docs/`. Writing and updating docs is
allowed and expected.

The only things that may look like comments are ones a tool executes or
parses:

- Go directives: `//go:build`, `//go:embed`, `//go:generate`, `//nolint`,
  `//lint:ignore`, `// Output:` in example tests, and the generated-code
  marker `// Code generated ... DO NOT EDIT.`
- `#!` shebang lines.
- The version tag after a pinned GitHub Action SHA
  (`uses: owner/action@<sha> # v1.2.3`), which Dependabot rewrites.
- `## description` target annotations in the `Makefile`, which `make help`
  prints.

`go test ./...` fails if any other comment exists
(`TestRepositoryHasNoComments` in `internal/repolint`). Do not weaken that
test or add to its allow-list to get a change through. The reasons that
comments used to carry live in `docs/DESIGN.md` ("Rationale") and
`docs/RELEASING.md`; keep them current in the same change as the code.

## Other rules

- Before handing back: `make check` (vet, gofmt, race tests with the
  coverage floor, comment guard).
- stdout is JSON only. Never print prose to stdout. See `docs/DESIGN.md`.
- Never let a token, client secret or signature reach stdout, stderr, an
  error message, `--dry-run` output, the schema or an MCP response.
- The endpoint registry in `internal/withingsapi` is the single source of
  truth. CLI commands, `schema` and MCP tools are generated from it.
- A new decoded command, device or reading must extend the device-readings
  test: add the device and its readings to
  `internal/withingsapi/data/devices.json` and `docs/DEVICE-READINGS.md`, and
  make `TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand`
  pass. A reading that cannot pass is listed in that test with its reason,
  never left out. Decoded output names every coded value and keeps the
  number; an undocumented code or model is passed through, never guessed.
- Every commit is GPG signed. Never commit unsigned.
- GitHub Actions are pinned to full commit SHAs. No GitHub PATs for
  automation; use the releaser GitHub App.
- After every push to `main`, check `README.md` and `AGENTS.md` are still
  true and fix them in the same sitting.
