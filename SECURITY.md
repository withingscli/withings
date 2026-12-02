# Security Policy

Only the latest release receives security fixes.

## Reporting a vulnerability

Do not open a public GitHub issue for security reports. Use GitHub's private
vulnerability reporting instead:
<https://github.com/withingscli/withings/security/advisories/new>

Please include a description of the issue and its impact, steps to reproduce,
and the output of `withings version`. Never include real access tokens,
refresh tokens or client secrets in a report.

## Verifying a release

Releases built by CI ship `checksums.txt` and a keyless cosign bundle
`checksums.txt.sigstore.json` (a release cut by hand with `make release-local`
has no bundle):

```sh
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/withingscli/withings/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
shasum -a 256 -c checksums.txt --ignore-missing
```
