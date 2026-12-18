# Security policy

Report suspected vulnerabilities privately using the repository's [security advisory form](https://github.com/lelianto/dbraft/security/advisories/new). Include the affected commit or version, relevant configuration with secrets removed, the observed impact, and steps using synthetic data. Use the repository's public issue tracker for ordinary bugs.

Security fixes target the default branch during early development. Check the [deployment isolation guide](docs/isolation.md) and [recovery guide](docs/recovery.md) when operating the worker. Store OAuth credentials, database credentials, the age identity, and the manifest key securely. Restrict credentials and remote folders per database and validate your recovery procedure with a disposable target.

## Automated CI security gates

Every pull request, push to `main`, and weekly schedule runs:

- **CodeQL** (GitHub default setup across Go, JavaScript/TypeScript, Python, and GitHub Actions).
- **`govulncheck`** for known Go standard library and module vulnerabilities.
- **`gosec`** for high-severity/high-confidence Go static security checks (with SARIF upload).
- **`Gitleaks`** for redacted secret scanning across Git history.
- **`Trivy`** for `CRITICAL` and `HIGH` dependency vulnerability and IaC/container misconfiguration scanning (with SARIF upload).
- **`npm audit --audit-level=high`** in `web/`.

### Remediation and exception workflow

1. High or critical findings fail the pull request check and must be fixed before merging.
2. Never print or commit secrets to reproduce a finding; use synthetic fixtures and redact values in logs.
3. Any temporary exception for a verified false positive must be scoped narrowly (exact rule ID or CVE) with a written rationale and expiry date in the PR description.
