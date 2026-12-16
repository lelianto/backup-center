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

func (c Catalog) Quota(ctx context.Context) (any, error) {
	name, _, _ := strings.Cut(c.Destination, ":")
	if !remotePattern.MatchString(c.Destination) {
		return nil, errors.New("invalid remote")
	}
	output, err := exec.CommandContext(ctx, "rclone", "about", name+":", "--json").Output()
	if err != nil {
		return nil, err
	}
	var quota struct {
		Total *int64 `json:"total"`
		Used  *int64 `json:"used"`
		Free  *int64 `json:"free"`
	}
	err = json.Unmarshal(output, &quota)
	return quota, err
}
