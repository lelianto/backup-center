# MongoDB adapter (experimental)
Install compatible MongoDB Database Tools. Set BACKUP_MONGO_CONFIG to a private 0600 YAML configuration file containing the MongoDB URI (with TLS enabled and certificate verification intact). Never commit the file.
Run backup-center mongo -output archive.gz for a local plaintext compressed archive, or backup-center remote-mongo -name unique.age for encrypted remote backup. Existing age, manifest and remote configuration is required.
For worker mode set BACKUP_SOURCE=mongo.
Recover using restore-archive with the trusted authenticated manifest and offline age identity. Output is a compressed MongoDB archive, not a PostgreSQL dump. Validate against a disposable MongoDB using mongorestore --gzip --archive=archive.gz --dryRun. Do not use --drop against production.
Opt-in integration test: set BACKUP_MONGO_INTEGRATION=1 and BACKUP_MONGO_TEST_RESTORE_CONFIG to a separate disposable target config, then go test ./internal/mongo -run TestMongoIntegration.
No oplog capture or point-in-time consistency guarantee for active writes; quiesce writes or use native snapshot/PITR for workloads requiring consistency. No live Atlas, full restore, or Google Drive test performed.
