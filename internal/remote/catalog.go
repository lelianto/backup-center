package remote

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/lelianto/dbraft/internal/backup"
)

var backupID = regexp.MustCompile("^[A-Za-z0-9_-]{1,100}$")
var ErrUnverified = errors.New("backup could not be verified")

type Catalog struct {
	Destination string
}

func (c Catalog) List(ctx context.Context) ([]string, error) {
	return c.list(ctx, "")
}

func (c Catalog) Delete(ctx context.Context, id string) error {
	manifest, err := c.Verify(ctx, id)
	if err != nil {
		return err
	}
	for _, path := range []string{manifest.Path, manifest.Path + ".json"} {
		if err := exec.CommandContext(ctx, "rclone", "deletefile", "--", path).Run(); err != nil {
			return errors.New("remote deletion failed")
		}
	}
	return nil
}

// Reconcile verifies the original archive or proves both objects are absent before retry.
func (c Catalog) Reconcile(ctx context.Context, id string) (bool, error) {
	if !backupID.MatchString(id) {
		return false, ErrUnverified
	}
	ids, err := c.list(ctx, id)
	if err != nil || len(ids) == 0 {
		return false, err
	}
	_, err = c.Verify(ctx, id)
	return err == nil, err
}

func (c Catalog) list(ctx context.Context, id string) ([]string, error) {
	if !remotePattern.MatchString(c.Destination) {
		return nil, errors.New("invalid remote")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"lsf", "--files-only"}
	if id != "" {
		args = append(args, "--include", "/"+id+".age", "--include", "/"+id+".age.json")
	}
	cmd := exec.CommandContext(ctx, "rclone", append(args, "--", c.Destination)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	ids := make(map[string]bool)
	scanner := bufio.NewScanner(stdout)
	for lines := 0; scanner.Scan(); lines++ {
		if lines >= 20000 {
			cancel()
			_ = cmd.Wait()
			return nil, errors.New("remote catalog exceeds limit")
		}
		name := scanner.Text()
		id, found := strings.CutSuffix(name, ".age.json")
		if !found {
			id, found = strings.CutSuffix(name, ".age")
		}
		if found && backupID.MatchString(id) {
			ids[id] = true
		}
	}
	if scanner.Err() != nil {
		cancel()
	}
	if err = cmd.Wait(); err != nil || scanner.Err() != nil {
		var exitErr *exec.ExitError
		if id != "" && scanner.Err() == nil && len(ids) == 0 && ctx.Err() == nil &&
			errors.As(err, &exitErr) && exitErr.ExitCode() == 3 {
			return []string{}, nil
		}
		return nil, errors.New("remote catalog unavailable")
	}
	result := make([]string, 0, len(ids))
	for id := range ids {
		result = append(result, id)
	}
	return result, nil
}

// Verify derives the remote object from server configuration before accepting its signed manifest.
func (c Catalog) Verify(ctx context.Context, id string) (Manifest, error) {
	m, err := c.authenticatedManifest(ctx, id)
	if err != nil {
		return Manifest{}, err
	}
	if verifyBytes(ctx, m) != nil {
		return Manifest{}, ErrUnverified
	}
	return m, nil
}

// Restore authenticates the remote manifest and checks the ciphertext while decrypting.
func (c Catalog) Restore(ctx context.Context, id, identity, dest string) (backup.Result, error) {
	if identity == "" || dest == "" {
		return backup.Result{}, errors.New("identity and output required")
	}
	m, err := c.authenticatedManifest(ctx, id)
	if err != nil {
		return backup.Result{}, err
	}
	return backup.Run(ctx, decryptSource{m, identity}, dest)
}

func (c Catalog) authenticatedManifest(ctx context.Context, id string) (Manifest, error) {
	if !backupID.MatchString(id) || !remotePattern.MatchString(c.Destination) {
		return Manifest{}, ErrUnverified
	}
	key, err := manifestKey()
	if err != nil {
		return Manifest{}, err
	}
	target := backupPath(c.Destination, id+".age")
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rclone", "cat", "--", target+".json")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Manifest{}, err
	}
	if err = cmd.Start(); err != nil {
		return Manifest{}, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(stdout, 65537))
	if readErr != nil || len(raw) > 65536 {
		cancel()
		_ = cmd.Wait()
		return Manifest{}, ErrUnverified
	}
	if err = cmd.Wait(); err != nil {
		return Manifest{}, ErrUnverified
	}
	var m Manifest
	if json.Unmarshal(raw, &m) != nil || m.Path != target || !validArchiveManifest(m) || m.VerifiedAt.IsZero() ||
		m.VerifiedAt.After(time.Now()) || AuthenticateManifest(m, key) != nil {
		return Manifest{}, ErrUnverified
	}
	return m, nil
}

type storageQuota struct {
	Total *int64 `json:"total"`
	Used  *int64 `json:"used"`
	Free  *int64 `json:"free"`
}

type storageDestination struct {
	Destination string `json:"destination"`
	Backend     string `json:"backend"`
}

type storageUsage struct {
	storageQuota
	storageDestination
	BackupBytes *int64 `json:"backupBytes"`
}

func (c Catalog) StorageDestination(ctx context.Context) (any, error) {
	return c.storageDestination(ctx)
}

func (c Catalog) storageDestination(ctx context.Context) (storageDestination, error) {
	if !remotePattern.MatchString(c.Destination) {
		return storageDestination{}, errors.New("invalid remote")
	}
	name, _, _ := strings.Cut(c.Destination, ":")
	destination := storageDestination{Destination: c.Destination}
	if output, err := storageCommand(ctx, time.Second, "listremotes", "--long"); err == nil {
		for _, line := range strings.Split(string(output), "\n") {
			if fields := strings.Fields(line); len(fields) >= 2 && strings.EqualFold(fields[0], name+":") {
				destination.Backend = fields[1]
				break
			}
		}
	}
	return destination, nil
}

func storageCommand(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return exec.CommandContext(commandCtx, "rclone", args...).Output()
}

func (c Catalog) Quota(ctx context.Context) (any, error) {
	destination, err := c.storageDestination(ctx)
	if err != nil {
		return nil, err
	}
	usage := storageUsage{storageDestination: destination}
	if output, err := storageCommand(ctx, 10*time.Second, "size", "--json", "--max-depth", "1",
		"--include", "/*.age", "--include", "/*.age.json", "--", c.Destination); err == nil {
		var size struct {
			Bytes    *int64 `json:"bytes"`
			Sizeless int64  `json:"sizeless"`
		}
		if json.Unmarshal(output, &size) == nil && size.Sizeless == 0 && size.Bytes != nil && *size.Bytes >= 0 {
			usage.BackupBytes = size.Bytes
		}
	}
	if output, err := storageCommand(ctx, 4*time.Second, "about", c.Destination, "--json"); err == nil {
		var quota storageQuota
		if json.Unmarshal(output, &quota) == nil {
			usage.storageQuota = quota
		}
	}
	return usage, nil
}
