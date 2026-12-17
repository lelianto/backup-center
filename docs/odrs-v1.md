# Open Data Resilience Standard (`odrs/v1`)

The Open Data Resilience Standard (`odrs/v1`) defines a portable, versioned backup manifest and recovery metadata format so independent backup and recovery tools can verify archives and coordinate recovery without vendor lock-in.

## Core Requirements

1. **Encrypted Artifacts Only**: `encryption.encrypted` MUST be `true` and `encryption.algorithm` MUST be non-empty (e.g., `age`). Unencrypted manifests MUST fail closed.
2. **Cryptographic Integrity**: `artifact.sha256` MUST contain the 64-character lowercase hexadecimal SHA-256 digest of the encrypted archive, matching `artifact.bytes`.
3. **Provenance**: `provenance` records `installationId`, `tool`, `toolVersion`, `engine`, `provider`, and UTC `capturedAt`.
4. **Compatibility & Exclusions**: `compatibility` declares `minEngineVersion`, `maxEngineVersion`, required `extensions`, and documented `exclusions`.
5. **Authentication & Strict Parsing**: Signatures use canonical HMAC-SHA256 over the JSON encoding with `signature` omitted. Decoders MUST reject unknown fields and trailing data.
6. **Federated Trust Boundaries**: Cross-installation manifest exchange requires an explicitly registered peer `installationId`, independent verification key, and allowed storage URI origin prefixes.

## Reference Implementation & Conformance

- Reference Go package: `pkg/odrs`
- Conformance test suite: `pkg/odrs/conformance`
- Legacy DBRaft v1/v2 interoperability: `odrs.FromLegacyManifest` and `odrs.ToLegacyManifest`
