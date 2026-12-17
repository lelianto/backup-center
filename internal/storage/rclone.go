package storage

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

var rcloneDestination = regexp.MustCompile(`^[A-Za-z0-9_-]+:[A-Za-z0-9_/-]*$`)

const ageHeader = "age-encryption.org/v1\n"

// RcloneBackend stores encrypted artifacts under a named rclone destination.
type RcloneBackend struct {
	destination string
}

var _ Backend = (*RcloneBackend)(nil)

func NewRcloneBackend(destination string) (*RcloneBackend, error) {
	if !rcloneDestination.MatchString(destination) {
		return nil, errors.New("invalid rclone destination")
	}
	remote, folder, _ := strings.Cut(destination, ":")
	if strings.HasPrefix(folder, "/") && strings.Trim(folder, "/") == "" {
		return &RcloneBackend{destination: remote + ":/"}, nil
	}
	return &RcloneBackend{destination: strings.TrimRight(destination, "/")}, nil
}

// ObjectPath returns the full rclone object name used in signed manifests.
func (r *RcloneBackend) ObjectPath(key string) (string, error) {
	if err := validateKey(key); err != nil {
		return "", err
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." {
			return "", ErrInvalidKey
		}
	}
	if strings.HasSuffix(r.destination, ":") || strings.HasSuffix(r.destination, "/") {
		return r.destination + key, nil
	}
	return r.destination + "/" + key, nil
}

func rcloneError(ctx context.Context, operation string, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var status *exec.ExitError
	if errors.As(err, &status) && (status.ExitCode() == 3 || status.ExitCode() == 4) {
		return ErrNotFound
	}
	return fmt.Errorf("rclone %s failed: %w", operation, err)
}

type rcloneFileInfo struct {
	Size    *int64
	ModTime time.Time
	IsDir   bool
}

func rcloneStat(ctx context.Context, object string) (rcloneFileInfo, error) {
	raw, err := exec.CommandContext(ctx, "rclone", "lsjson", "--stat", "--", object).Output()
	if err != nil {
		return rcloneFileInfo{}, rcloneError(ctx, "stat", err)
	}
	var info *rcloneFileInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return rcloneFileInfo{}, errors.New("invalid rclone stat response")
	}
	if info == nil || info.IsDir {
		return rcloneFileInfo{}, ErrNotFound
	}
	if info.Size == nil {
		return rcloneFileInfo{}, errors.New("rclone stat missing object size")
	}
	return *info, nil
}

func (r *RcloneBackend) putFile(ctx context.Context, key, source string) error {
	object, err := r.ObjectPath(key)
	if err != nil {
		return err
	}
	if _, err := rcloneStat(ctx, object); err == nil {
		return ErrAlreadyExists
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	cmd := exec.CommandContext(ctx, "rclone", "copyto", "--immutable", "--checksum", "--", source, object)
	return rcloneError(ctx, "upload", cmd.Run())
}

func verifyAgeObject(ctx context.Context, spec ObjectSpec, source io.Reader, dest io.Writer) error {
	if err := validateEncryptedSpec(spec); err != nil {
		return err
	}
	if spec.Encryption != "age" {
		return ErrUnencryptedUpload
	}
	buffered := bufio.NewReader(source)
	prefix, err := buffered.Peek(len(ageHeader))
	if err != nil || string(prefix) != ageHeader {
		return ErrUnencryptedUpload
	}
	hash := sha256.New()
	buffer := make([]byte, 32*1024)
	remaining := spec.Bytes
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := buffered.Read(buffer)
		remaining -= int64(n)
		if remaining < 0 {
			return ErrIntegrityMismatch
		}
		if _, err := dest.Write(buffer[:n]); err != nil {
			return err
		}
		_, _ = hash.Write(buffer[:n])
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if remaining != 0 || hex.EncodeToString(hash.Sum(nil)) != spec.SHA256 {
		return ErrIntegrityMismatch
	}
	return nil
}

func (r *RcloneBackend) PutEncrypted(ctx context.Context, spec ObjectSpec, source io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", "dbraft-rclone-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := verifyAgeObject(ctx, spec, source, tmp); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return r.putFile(ctx, spec.Key, tmp.Name())
}

// PutEncryptedFile verifies and publishes a ciphertext file in caller-owned
// private staging. The caller must keep the file unchanged until this returns.
func (r *RcloneBackend) PutEncryptedFile(ctx context.Context, spec ObjectSpec, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := verifyAgeObject(ctx, spec, file, io.Discard); err != nil {
		return err
	}
	return r.putFile(ctx, spec.Key, path)
}

const MaxManifestBytes = 65536

// PutManifest publishes a signed manifest sidecar prepared by the backup pipeline.
func (r *RcloneBackend) PutManifest(ctx context.Context, key string, data []byte) error {
	if !strings.HasSuffix(key, ".age.json") || len(data) > MaxManifestBytes || !json.Valid(data) {
		return errors.New("invalid rclone manifest sidecar")
	}
	tmp, err := os.CreateTemp("", "dbraft-manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return r.putFile(ctx, key, tmp.Name())
}

type rcloneReader struct {
	ctx     context.Context
	cancel  context.CancelFunc
	process *exec.Cmd
	stdout  io.ReadCloser
	waited  bool
	waitErr error
}

func (r *rcloneReader) finish() error {
	if !r.waited {
		r.waitErr = rcloneError(r.ctx, "download", r.process.Wait())
		r.waited = true
		r.cancel()
	}
	return r.waitErr
}

func (r *rcloneReader) Read(p []byte) (int, error) {
	n, err := r.stdout.Read(p)
	if err == io.EOF {
		if waitErr := r.finish(); waitErr != nil {
			err = waitErr
		}
	}
	return n, err
}

func (r *rcloneReader) Close() error {
	if !r.waited {
		r.cancel()
		_ = r.stdout.Close()
		_ = r.finish()
	}
	return nil
}

func (r *RcloneBackend) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	object, err := r.ObjectPath(key)
	if err != nil {
		return nil, err
	}
	if _, err := rcloneStat(ctx, object); err != nil {
		return nil, err
	}
	return openRcloneObject(ctx, object)
}

func openRcloneObject(ctx context.Context, object string) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "rclone", "cat", "--", object)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		mapped := rcloneError(ctx, "download", err)
		cancel()
		return nil, mapped
	}
	return &rcloneReader{ctx: ctx, cancel: cancel, process: cmd, stdout: stdout}, nil
}

func (r *RcloneBackend) Stat(ctx context.Context, key string) (ObjectMeta, error) {
	object, err := r.ObjectPath(key)
	if err != nil {
		return ObjectMeta{}, err
	}
	info, err := rcloneStat(ctx, object)
	if err != nil {
		return ObjectMeta{}, err
	}
	reader, err := openRcloneObject(ctx, object)
	if err != nil {
		return ObjectMeta{}, err
	}
	defer reader.Close()
	hash := sha256.New()
	bytes, err := io.Copy(hash, reader)
	if err != nil {
		return ObjectMeta{}, err
	}
	if *info.Size >= 0 && bytes != *info.Size {
		return ObjectMeta{}, ErrIntegrityMismatch
	}
	return ObjectMeta{Key: key, Bytes: bytes, SHA256: hex.EncodeToString(hash.Sum(nil)),
		Encryption: "age", StoredAt: info.ModTime.UTC()}, nil
}

func (r *RcloneBackend) List(ctx context.Context, prefix string) ([]string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rclone", "lsf", "--recursive", "--files-only", "--", r.destination)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return nil, rcloneError(ctx, "list", err)
	}
	var keys []string
	scanner := bufio.NewScanner(stdout)
	for lines := 0; scanner.Scan(); lines++ {
		if lines >= 20000 {
			cancel()
			_ = cmd.Wait()
			return nil, errors.New("rclone storage listing exceeds limit")
		}
		key := scanner.Text()
		if strings.HasPrefix(key, prefix) && validateKey(key) == nil {
			keys = append(keys, key)
		}
	}
	if err := scanner.Err(); err != nil {
		cancel()
		_ = cmd.Wait()
		return nil, err
	}
	err = rcloneError(ctx, "list", cmd.Wait())
	if errors.Is(err, ErrNotFound) && len(keys) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slices.Sort(keys)
	return keys, nil
}

func (r *RcloneBackend) Delete(ctx context.Context, key string) error {
	object, err := r.ObjectPath(key)
	if err != nil {
		return err
	}
	return rcloneError(ctx, "delete", exec.CommandContext(ctx, "rclone", "deletefile", "--", object).Run())
}

func (r *RcloneBackend) Capabilities() Capabilities {
	return Capabilities{Name: "rclone", ImmutableWrites: true, EncryptedOnly: true}
}
