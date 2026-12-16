# Manifest key rotation

Remote backups use a signed manifest to authenticate the archive path, size, SHA-256 digest, and verification time. Previously one `DBRAFT_MANIFEST_KEY_FILE` signed and verified every manifest. Rotating that key made older backups unverifiable.

A keyring lets the worker sign new manifests with the active key while restoring older manifests with retired keys. The feature is fail closed: unknown key IDs, unreadable or shared key files, and ambiguous configuration are rejected.

## Two modes

- **Single key (existing deployments).** Set only `DBRAFT_MANIFEST_KEY_FILE`. Manifests keep version 1 with no key ID. Nothing changes for existing installations and archives.
- **Keyring (rotation).** Set only `DBRAFT_MANIFEST_KEYRING_FILE`. New manifests are version 2 and include a `KeyID` signed with the HMAC. Old version 1 manifests are accepted only when a key in the ring authenticates them.

Do not set both variables. `dbraft` refuses to start a backup, verification, restore, or `check-config` when both are set.

## Keyring file

The keyring is a private regular file, mode `0400` or `0600`, at most 64 KiB. It lists the active key ID and the path to each key file. Relative paths resolve from the keyring file's directory.

```json
{
  "active": "2026-12",
  "keys": {
    "2025-06": "manifest-2025-06.key",
    "2026-12": "manifest-2026-12.key"
  }
}
```

Rules:

- The keyring and every key file must be a regular file with no group or other permission bits.
- Each key must contain at least 32 bytes.
- Key IDs use letters, digits, dots, underscores, and hyphens, up to 64 characters.
- Unknown JSON fields and trailing data are rejected.
- The active key ID must exist in `keys`.
- Keep the keyring and key files in a private directory readable only by the DBRaft service user.

## Rotation procedure

1. Generate the new key on a trusted machine with mode `0600`:

   ```sh
   umask 077
   openssl rand -out manifest-2026-12.key 32
   ```

2. Store a protected off-host copy of the new key with the other recovery keys.
3. Copy the new key to the worker host and add it to the keyring file under a new ID. Keep the old key entry.
4. Change `active` to the new key ID. Update `DBRAFT_MANIFEST_KEYRING_FILE` if the path changes, and remove `DBRAFT_MANIFEST_KEY_FILE` from the environment.
5. Run `dbraft check-config -source <engine>` to validate the keyring and permissions.
6. Run one backup into a fresh test prefix with synthetic data. Verify that the new manifest has `"Version": 2`, the expected `"KeyID"`, and that `dbraft restore-archive -id ...` works. Verify that an older backup still restores and that `dbraft verify -manifest old-manifest.json` still succeeds.
7. Do not remove retired keys until every manifest signed with them has passed the retention period or has been re-signed by a new backup. A backup cannot be re-signed without its archive and age identity, so keeping the key is simpler.

Repeat the drill on the recovery host before relying on rotation in production. The recovery host needs the same keyring file and all retired keys that are still inside the retention window.

## Failure behavior

- A version 2 manifest with a `KeyID` missing from the ring fails verification.
- A tampered manifest, archive, or key ID fails verification.
- A version 1 manifest with a keyring is accepted only if one ring key authenticates it.
- A version 2 manifest with only a single key file configured fails verification.
- The keyring file, key files, and environment configuration are checked during `dbraft check-config`, backup, verification, and restore.
