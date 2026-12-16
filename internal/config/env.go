package config

import "os"

// Env reads the canonical DBRaft setting, falling back to the legacy key
// only when the canonical key is absent. An explicit empty value still wins.
func Env(key string) string {
	if value, ok := os.LookupEnv("DBRAFT_" + key); ok {
		return value
	}
	return os.Getenv("BACKUP_" + key)
}
