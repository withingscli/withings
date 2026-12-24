# Releasing withings

How a release is cut, what the pipeline does, and why it is set up this way. The configuration files carry no comments (see [CLAUDE.md](../CLAUDE.md), rule 2); this file is where their reasons live.

| File | Role |
|------|------|
| `.goreleaser.yaml` | GoReleaser v2 configuration: builds, archives, checksums, SBOMs, signature, Homebrew cask, GitHub release |
| `.github/workflows/release.yml` | runs GoReleaser when a `v*` tag is pushed, then calls `publish-mcp.yml` |
| `.github/workflows/publish-mcp.yml` | publishes the release to the official MCP Registry |
| `.github/workflows/ci.yml` | tests, coverage floor, gofmt, govulncheck and `goreleaser check` on every push to `main` and every pull request |
| `scripts/cosign-sign.sh` | the signing step, gated by `WITHINGS_RELEASE_ATTEST` |
| `scripts/build-mcpb.sh` | packs the MCP bundle `wcli_X.Y.Z.mcpb` from the built binaries |
| `scripts/mcp-server-json.sh` | prints `server.json` filled in for one release |
| `mcpb/manifest.json`, `mcpb/launch-linux.sh` | the bundle's manifest and its Linux launcher |
| `server.json` | the MCP Registry entry, with placeholders the release replaces |
| `Makefile` | `release-check`, `snapshot`, `release-local` |

## The normal release

1. Make sure `main` is green and `CHANGELOG.md` has the new version's section.
2. Tag and push. The tag must be GPG signed, like every commit in this repository.

   ```sh
   git tag -s v0.2.0 -m "v0.2.0"
   git push origin main v0.2.0
   ```

3. `release.yml` runs GoReleaser, which:
   - runs `go mod tidy`;
   - builds `wcli` for darwin, linux and windows on amd64 and arm64 (not windows/arm64), with `CGO_ENABLED=0`, `-trimpath`, and the version, short commit and date linked into `main.version`, `main.commit` and `main.date`;
   - packs one archive per target (`tar.gz`, `zip` on Windows) containing the binary, `README.md`, `AGENTS.md` and `LICENSE`;
   - joins the two darwin binaries into one universal binary and packs the MCP bundle `wcli_X.Y.Z.mcpb` (see [MCP bundle and MCP Registry](#mcp-bundle-and-mcp-registry));
   - writes `checksums.txt` (SHA-256), bundle included;
   - writes one SPDX SBOM per archive with syft;
   - signs `checksums.txt` with cosign;
   - creates the GitHub release `vX.Y.Z` with notes built from the commit log (commits starting `docs:`, `test:` or `ci:` are left out), marked as a prerelease automatically when the tag has a prerelease suffix;
   - pushes `Casks/wcli.rb` to `withingscli/homebrew-withings`, except for a prerelease (`skip_upload: auto`).

4. `publish-mcp.yml` registers the version with the MCP Registry.
5. Check the release page, then `brew install withingscli/withings/wcli` and `wcli version`.

Release notes come from commit subjects, so the [Conventional Commits](../CONTRIBUTING.md#commit-messages) prefix matters.

## Dry runs

```sh
make release-check   # goreleaser check: validates .goreleaser.yaml
make snapshot        # goreleaser release --snapshot --clean: every archive and the cask in dist/, nothing published
```

Neither needs credentials, syft or cosign. A snapshot is versioned as the next patch release with a `-next` suffix. CI runs `goreleaser check` on every pull request so that a broken release configuration is caught there and not on tag day.

## Secrets and tokens

| Name | Where | Purpose |
|------|-------|---------|
| `GITHUB_TOKEN` | provided by Actions | creates the GitHub release in this repository |
| `RELEASER_APP_CLIENT_ID` | organization variable | client ID of the organization's releaser GitHub App, `withingscli-releaser` (not secret) |
| `RELEASER_APP_PRIVATE_KEY` | organization secret | that App's private key |
| `HOMEBREW_TAP_GITHUB_TOKEN` | environment variable for GoReleaser | the token that pushes the cask |

The default Actions token is scoped to this repository only and cannot push to a second one. The workflow therefore mints a short-lived installation token from the releaser GitHub App, limited to `homebrew-withings`, in its "Mint tap-push token" step, and passes it to GoReleaser as `HOMEBREW_TAP_GITHUB_TOKEN`. No personal access tokens are used for automation.

The workflow's permissions are `contents: write`, to create the release, and `id-token: write`, for the keyless cosign signature.

Everything the workflows download is pinned to exact content, and `internal/repolint/pins_test.go` fails when something is not:

| What | Pinned by |
|------|-----------|
| GitHub Actions | full commit SHA |
| `govulncheck` | commit SHA in `ci.yml` and the `Makefile` (`039e9e7f` is v1.11.0) |
| GoReleaser | version, plus `GORELEASER_SHA256`, the digest of the linux/amd64 `goreleaser` binary, in `ci.yml` and `release.yml` |
| `mcp-publisher` | version, plus `MCP_PUBLISHER_SHA256`, the digest of its linux/amd64 archive, in `publish-mcp.yml` |
| syft, cosign | the version built into their pinned installer actions |
| Go modules | `go.sum` |

Dependabot does not move `govulncheck`, GoReleaser or `mcp-publisher`; change the version and the digest together by hand. For GoReleaser, download `goreleaser_Linux_x86_64.tar.gz`, check it against the release's `checksums.txt`, unpack it and run `sha256sum goreleaser`.

Every action is pinned to a full commit SHA. The version after the SHA (`# v7.0.1`) is the one comment-like thing allowed in a workflow file, because Dependabot reads and rewrites it.

## SBOMs and the cosign signature: `WITHINGS_RELEASE_ATTEST`

The supply-chain extras are off unless `WITHINGS_RELEASE_ATTEST=1`. `release.yml` sets it; a laptop without syft, cosign or a GitHub OIDC identity does not, so snapshots and local releases work without them.

- **SBOMs.** The `sboms` block has a `disable` template that reads the variable. It needs syft on `PATH`, which the workflow installs.
- **Signature.** Signing is keyless: cosign with GitHub's OIDC identity. Only `checksums.txt` is signed; verifying it transitively verifies every archive. The bundle `checksums.txt.sigstore.json` holds signature and certificate in one file.
- **Where the gate is.** GoReleaser's `signs` block has no disable switch, so the gate is in `scripts/cosign-sign.sh`, which GoReleaser calls as `cosign-sign.sh <artifact> <signature>`. Without `WITHINGS_RELEASE_ATTEST=1` the script says so and exits 0 without writing anything, and the release simply has no signature. With it, the script runs `cosign sign-blob --yes --bundle=<signature> <artifact>`.
- **Before GoReleaser v3.** GoReleaser 2.x logs "the signer did not write ..." for an unsigned run and carries on. It announces that v3 will make that an error, so this gate has to be revisited before moving to v3.

## Homebrew cask and macOS Gatekeeper

The tap gets a cask, not a formula: `brews:` formulas are deprecated in GoReleaser v2.

The darwin binaries are not Developer ID signed or notarized; the project has no Apple credentials yet. The cask therefore strips the Gatekeeper quarantine attribute after install (`xattr -dr com.apple.quarantine` on the staged binary, macOS only). Without that step users see "wcli is damaged and cannot be opened".

When Apple credentials exist, the place for signing and notarization is a `hooks.post` entry on the build in `.goreleaser.yaml` that runs a script per binary. A sketch of that script's contract: `scripts/macos-sign.sh "{{ .Os }}" "{{ .Path }}"`, doing nothing for targets other than darwin and nothing when the credentials are absent. Once it is in place, delete the quarantine-stripping hook from the cask.

## MCP bundle and MCP Registry

`wcli` is listed in the official [MCP Registry](https://registry.modelcontextprotocol.io) as `io.github.withingscli/wcli`. The registry stores metadata only and must point at a package it knows how to verify. For a Go binary the only fitting kind is an MCP bundle (`.mcpb`) attached to a GitHub release, so every release carries one.

**The bundle.** `wcli_X.Y.Z.mcpb` is a zip with `manifest.json`, `LICENSE` and a `server/` directory. An MCPB manifest can choose a command per operating system but not per CPU, which decides the layout:

| File in `server/` | Used on | What it is |
|---|---|---|
| `wcli` | macOS | universal binary (amd64 and arm64) |
| `wcli.exe` | Windows | amd64 binary |
| `wcli-linux` | Linux | `mcpb/launch-linux.sh`, which runs one of the two below by `uname -m` |
| `wcli-linux-amd64`, `wcli-linux-arm64` | Linux | the binaries |

The bundle starts `wcli mcp serve` with no flags: read-only, public tools. `mcpb/manifest.json` lists those tools by name; `TestBundleManifestListsExactlyTheToolsOfADefaultSession` fails when the list and the server disagree.

**Where it is built.** GoReleaser has no bundle step, so `scripts/build-mcpb.sh` runs as the `post` hook of the `universal_binaries` block. That is the first point where every binary exists, and it is before the checksum and release steps, which pick the file up through their `extra_files` globs. The universal binary has its own id (`wcli-universal`) and `archives` is limited to the id `wcli`, so the archives and the cask are unchanged. The script needs `jq` and `zip`.

**The registry entry.** `server.json` and `mcpb/manifest.json` are committed with the version `0.0.0`, and `server.json` with an all-zero hash. The release fills them in: `build-mcpb.sh` writes the version into the bundle's manifest, and `scripts/mcp-server-json.sh <version> <bundle>` prints `server.json` with the version, the download URL and the bundle's SHA-256. The registry does not check that hash; clients do, before they install.

**Publishing.** `publish-mcp.yml` downloads the bundle from the release, checks it against `checksums.txt`, writes `server.json`, and publishes with `mcp-publisher`, pinned to a version and verified with cosign before use. It logs in with GitHub OIDC: the registry grants `io.github.withingscli/*` to workflows of this organization, so there is no token or secret to store. It runs in three ways:

- on `release: published`, which is what a `make release-local` release triggers;
- called by `release.yml` after GoReleaser, because a release created with the Actions token does not raise that event;
- by hand: `gh workflow run publish-mcp.yml -f tag=vX.Y.Z`.

A prerelease is not published. A version can be published once; the registry refuses a second publish of the same version, and a published version's metadata cannot be changed.

## First release, or releasing from a laptop

`make release-local` cuts a real release of the tag on `HEAD` from a maintainer's machine. It is the path for the very first release, when the organization's releaser App and its `RELEASER_APP_CLIENT_ID` variable and `RELEASER_APP_PRIVATE_KEY` secret do not exist yet, and the fallback when Actions is down.

It publishes the GitHub release and pushes the cask using your own `gh` login for both tokens, so that login needs push access to `withingscli/withings` and `withingscli/homebrew-withings`.

```sh
git tag -s v0.2.0 -m "v0.2.0"
git push origin main v0.2.0
make release-local
```

The target refuses to run unless `goreleaser` is installed, `gh` is logged in, the working tree is clean and `HEAD` carries a tag.

Pushing the tag also triggers `release.yml`. If the releaser App's variable or secret is missing, that run fails at "Mint tap-push token", before it publishes anything, so it cannot collide with the local release. They exist now, so let CI do the release and do not run `make release-local` for the same tag.

A local release has no SBOMs and no cosign signature unless you export `WITHINGS_RELEASE_ATTEST=1`. Without it the target passes `--skip=sign` to GoReleaser: the gated signer writes no signature file, and uploading that missing file would otherwise fail the release after the draft is created, which is what happened on the first v0.1.0 attempt. That needs syft and cosign installed, and the signature then carries your own identity, not the GitHub Actions one.

## CI

`ci.yml` runs on pushes to `main` and on pull requests, and a newer run for the same ref cancels the older one.

- **test**: build, vet and the race test suite on Linux, macOS and Windows. `WITHINGS_KEYRING_BACKEND=file` is set so CI never touches a real keyring; the encrypted-file store is the tested path everywhere. The comment guard runs here as part of `go test ./...`.
- **cover**: `make cover` on Linux, which fails when total statement coverage is under the floor in the `Makefile`.
- **fmt**: `gofmt -l .` must print nothing.
- **vuln**: `govulncheck ./...` at a pinned commit.
- **goreleaser-check**: `goreleaser check` at the pinned GoReleaser version the release uses.

Dependabot proposes Go module and GitHub Actions updates weekly, each ecosystem grouped into one pull request.
