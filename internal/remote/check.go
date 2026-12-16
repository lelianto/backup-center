package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// CheckConfig checks the encryption settings and looks up the rclone remote
// in the local configuration, without exporting a database or writing a backup.
func CheckConfig(ctx context.Context, recipient, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !recipientPattern.MatchString(recipient) {
		return errors.New("DBRAFT_AGE_RECIPIENT must be a native age public recipient")
	}
	if !remotePattern.MatchString(destination) {
		return errors.New("DBRAFT_REMOTE must be a named rclone remote with an optional folder")
	}
	if _, err := loadManifestKeys(); err != nil {
		return fmt.Errorf("check manifest key configuration: %w", err)
	}
	// A nil Stdin supplies an empty input, and a nil Stdout discards the ciphertext.
	err := exec.CommandContext(ctx, "age", "--encrypt", "--recipient", recipient).Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("age could not encrypt with DBRAFT_AGE_RECIPIENT: %w", err)
	}
	output, err := exec.CommandContext(ctx, "rclone", "listremotes").Output()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("rclone could not list configured remotes: %w", err)
	}
	name, _, _ := strings.Cut(destination, ":")
	// rclone lowercases the names it lists for environment-defined remotes.
	fromEnv := os.Getenv("RCLONE_CONFIG_"+strings.ToUpper(name)+"_TYPE") != ""
	for _, line := range strings.Split(string(output), "\n") {
		remote := strings.TrimSuffix(line, "\r")
		if remote == name+":" || (fromEnv && remote == strings.ToLower(name)+":") {
			return nil
		}
	}
	return errors.New("DBRAFT_REMOTE names a remote missing from the rclone configuration")
}
