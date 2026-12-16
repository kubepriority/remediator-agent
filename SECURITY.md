# Security Policy

## Reporting a Vulnerability

Report security vulnerabilities privately to `security@kubepriority.com.br`.

## Signing and Verification

- Windows binaries distributed in GitHub Releases are built exclusively by GitHub Actions from tagged commits on `main`.
- Free code signing provided by [SignPath.io](https://signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).
- Every release publishes `SHA256SUMS.txt` for independent integrity verification.
- The agent is strictly read-only: no shell execution, no plaintext passwords in `conf.d/*.yaml`, and TLS >= 1.2 (optional mTLS) for all coordinator traffic.
