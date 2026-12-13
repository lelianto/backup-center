# Phase 1
Local import CLI and source abstraction. Requires Go 1.23+ and a filesystem supporting hard links.
Use synthetic data only: local exports are not encrypted yet.
Run: go run ./cmd/backup-center import -input sample.txt -output sample.backup
Run tests: go test ./...
Next: pg_dump adapter, cancellation and empty-output tests, encryption before remote upload, restore validation. SHA-256 here is a digest, not proof of successful restoration.
