# Security policy

Report suspected vulnerabilities privately using the repository's [security advisory form](https://github.com/lelianto/backup-center/security/advisories/new). Include the affected commit or version, relevant configuration with secrets removed, the observed impact, and steps using synthetic data. Use the repository's public issue tracker for ordinary bugs.

Security fixes target the default branch during early development. Check the [deployment isolation guide](docs/isolation.md) and [recovery guide](docs/recovery.md) when operating the worker. Store OAuth credentials, database credentials, the age identity, and the manifest key securely. Restrict credentials and remote folders per database and validate your recovery procedure with a disposable target.
