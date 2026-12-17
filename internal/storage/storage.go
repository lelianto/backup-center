// Package storage provides pluggable Bring-Your-Own-Storage backends that
// fail closed on unencrypted uploads, integrity mismatches, and overwrites.
package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnencryptedUpload = errors.New("refusing to upload unencrypted backup artifact")
	ErrAlreadyExists     = errors.New("backup object already exists; overwrite refused")
	ErrIntegrityMismatch = errors.New("artifact integrity checksum mismatch")
	ErrNotFound          = errors.New("backup object not found")
	ErrInvalidKey        = errors.New("invalid storage object key")
)

var safeKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,254}$`)

// ObjectSpec describes an encrypted artifact to publish into storage.
type ObjectSpec struct {
	Key        string
	SHA256     string
	Bytes      int64
	Encrypted  bool
	Encryption string
	Metadata   map[string]string
}

// ObjectMeta describes a stored backup object.
type ObjectMeta struct {
	Key        string
	Bytes      int64
	SHA256     string
	Encryption string
	StoredAt   time.Time
}

// Capabilities declares backend features such as immutability and object lock.
type Capabilities struct {
	Name            string
	SupportsLock    bool
	ImmutableWrites bool
	EncryptedOnly   bool
}

// Backend is the pluggable BYO storage interface.
type Backend interface {
	PutEncrypted(ctx context.Context, spec ObjectSpec, r io.Reader) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Stat(ctx context.Context, key string) (ObjectMeta, error)
	List(ctx context.Context, prefix string) ([]string, error)
	Delete(ctx context.Context, key string) error
	Capabilities() Capabilities
}

func validateKey(key string) error {
	if !safeKeyPattern.MatchString(key) || strings.Contains(key, "..") || strings.HasPrefix(key, "/") || strings.Contains(key, "\\") {
		return ErrInvalidKey
	}
	return nil
}

func validateEncryptedSpec(spec ObjectSpec) error {
	if err := validateKey(spec.Key); err != nil {
		return err
	}
	if !spec.Encrypted || strings.TrimSpace(spec.Encryption) == "" {
		return ErrUnencryptedUpload
	}
	if spec.Bytes <= 0 || len(spec.SHA256) != 64 {
		return ErrIntegrityMismatch
	}
	return nil
}

// LocalBackend stores encrypted backup artifacts on the local filesystem without overwriting.
type LocalBackend struct {
	root string
}

// NewLocalBackend creates a non-overwriting local filesystem storage backend.
func NewLocalBackend(root string) (*LocalBackend, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("storage root required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0700); err != nil {
		return nil, err
	}
	return &LocalBackend{root: abs}, nil
}

func (l *LocalBackend) resolve(key string) (string, error) {
	if err := validateKey(key); err != nil {
		return "", err
	}
	full := filepath.Join(l.root, filepath.FromSlash(key))
	rel, err := filepath.Rel(l.root, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", ErrInvalidKey
	}
	return full, nil
}

func (l *LocalBackend) PutEncrypted(ctx context.Context, spec ObjectSpec, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateEncryptedSpec(spec); err != nil {
		return err
	}
	dest, err := l.resolve(spec.Key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".dbraft-obj-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	h := sha256.New()
	var n int64
	buf := make([]byte, 32*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		nr, rerr := r.Read(buf)
		if nr > 0 {
			nw, werr := io.MultiWriter(tmp, h).Write(buf[:nr])
			n += int64(nw)
			if werr != nil {
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if n != spec.Bytes || hex.EncodeToString(h.Sum(nil)) != spec.SHA256 {
		return ErrIntegrityMismatch
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), dest); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrAlreadyExists
		}
		return err
	}
	return nil
}

func (l *LocalBackend) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := l.resolve(key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return f, nil
}

func (l *LocalBackend) Stat(ctx context.Context, key string) (ObjectMeta, error) {
	if err := ctx.Err(); err != nil {
		return ObjectMeta{}, err
	}
	path, err := l.resolve(key)
	if err != nil {
		return ObjectMeta{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ObjectMeta{}, ErrNotFound
		}
		return ObjectMeta{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ObjectMeta{}, err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ObjectMeta{}, err
	}
	return ObjectMeta{
		Key:        key,
		Bytes:      info.Size(),
		SHA256:     hex.EncodeToString(h.Sum(nil)),
		Encryption: "age",
		StoredAt:   info.ModTime().UTC(),
	}, nil
}

func (l *LocalBackend) List(ctx context.Context, prefix string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var keys []string
	err := filepath.WalkDir(l.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() || strings.HasPrefix(d.Name(), ".dbraft-obj-") {
			return nil
		}
		rel, err := filepath.Rel(l.root, path)
		if err != nil {
			return err
		}
		k := filepath.ToSlash(rel)
		if prefix == "" || strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(keys)
	return keys, nil
}

func (l *LocalBackend) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := l.resolve(key)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (l *LocalBackend) Capabilities() Capabilities {
	return Capabilities{
		Name:            "local",
		SupportsLock:    false,
		ImmutableWrites: true,
		EncryptedOnly:   true,
	}
}

// MemoryBackend is an in-memory encrypted-only backend for deterministic testing.
type MemoryBackend struct {
	mu      sync.RWMutex
	name    string
	objects map[string]memObj
}

type memObj struct {
	data []byte
	meta ObjectMeta
}

func NewMemoryBackend(name string) *MemoryBackend {
	if name == "" {
		name = "memory"
	}
	return &MemoryBackend{name: name, objects: make(map[string]memObj)}
}

func (m *MemoryBackend) PutEncrypted(ctx context.Context, spec ObjectSpec, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateEncryptedSpec(spec); err != nil {
		return err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != spec.Bytes || hex.EncodeToString(sum[:]) != spec.SHA256 {
		return ErrIntegrityMismatch
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.objects[spec.Key]; exists {
		return ErrAlreadyExists
	}
	m.objects[spec.Key] = memObj{
		data: bytes.Clone(data),
		meta: ObjectMeta{
			Key:        spec.Key,
			Bytes:      int64(len(data)),
			SHA256:     spec.SHA256,
			Encryption: spec.Encryption,
			StoredAt:   time.Now().UTC(),
		},
	}
	return nil
}

func (m *MemoryBackend) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	obj, ok := m.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(bytes.Clone(obj.data))), nil
}

func (m *MemoryBackend) Stat(ctx context.Context, key string) (ObjectMeta, error) {
	if err := ctx.Err(); err != nil {
		return ObjectMeta{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	obj, ok := m.objects[key]
	if !ok {
		return ObjectMeta{}, ErrNotFound
	}
	return obj.meta, nil
}

func (m *MemoryBackend) List(ctx context.Context, prefix string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	keys := make([]string, 0, len(m.objects))
	for k := range m.objects {
		if prefix == "" || strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (m *MemoryBackend) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.objects[key]; !ok {
		return ErrNotFound
	}
	delete(m.objects, key)
	return nil
}

func (m *MemoryBackend) Capabilities() Capabilities {
	return Capabilities{
		Name:            fmt.Sprintf("memory:%s", m.name),
		SupportsLock:    false,
		ImmutableWrites: true,
		EncryptedOnly:   true,
	}
}
