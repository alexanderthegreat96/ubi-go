// Package apikeys manages the API keys that clients send in the X-Api-Key
// header. Keys are kept in a local JSON file.
package apikeys

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// DefaultPath is relative to the working directory. Docker mounts the whole
// data directory, because Save replaces the file and a mounted file cannot be
// replaced.
const DefaultPath = "data/api-keys.json"

const keyBytes = 32

var namePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type APIKey struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// Store reads the file on every call, so keys added or removed through the CLI
// apply to a running server without a restart.
type Store struct {
	path string
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

// List returns every key. A missing file means no keys exist yet.
func (s *Store) List() ([]APIKey, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading API keys: %w", err)
	}

	var keys []APIKey
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", s.path, err)
	}
	return keys, nil
}

// Add generates and stores a new key under a unique name.
func (s *Store) Add(name string) (APIKey, error) {
	if name == "" {
		return APIKey{}, errors.New("a key name is required")
	}
	if !namePattern.MatchString(name) {
		return APIKey{}, fmt.Errorf("invalid key name %q: use up to 64 letters, digits, dots, dashes or underscores", name)
	}

	keys, err := s.List()
	if err != nil {
		return APIKey{}, err
	}
	for _, k := range keys {
		if k.Name == name {
			return APIKey{}, fmt.Errorf("an API key named %q already exists", name)
		}
	}

	secret := make([]byte, keyBytes)
	if _, err := rand.Read(secret); err != nil {
		return APIKey{}, fmt.Errorf("generating API key: %w", err)
	}
	created := APIKey{Name: name, Key: hex.EncodeToString(secret)}
	if err := s.save(append(keys, created)); err != nil {
		return APIKey{}, err
	}
	return created, nil
}

// Remove deletes the key with the given name.
func (s *Store) Remove(name string) error {
	if name == "" {
		return errors.New("a key name is required")
	}
	keys, err := s.List()
	if err != nil {
		return err
	}

	kept := make([]APIKey, 0, len(keys))
	for _, k := range keys {
		if k.Name != name {
			kept = append(kept, k)
		}
	}
	if len(kept) == len(keys) {
		return fmt.Errorf("no API key named %q", name)
	}
	return s.save(kept)
}

// Valid reports whether candidate matches a stored key.
func (s *Store) Valid(candidate string) (bool, error) {
	if candidate == "" {
		return false, nil
	}
	keys, err := s.List()
	if err != nil {
		return false, err
	}

	// Hashing gives equal lengths, which the constant-time compare needs.
	want := sha256.Sum256([]byte(candidate))
	valid := false
	for _, k := range keys {
		got := sha256.Sum256([]byte(k.Key))
		if subtle.ConstantTimeCompare(want[:], got[:]) == 1 {
			valid = true
		}
	}
	return valid, nil
}

// save writes to a temporary file and renames it, so the server never reads a
// half-written file. os.CreateTemp creates the file with 0600 permissions.
func (s *Store) save(keys []APIKey) error {
	raw, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding API keys: %w", err)
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".api-keys-*.tmp")
	if err != nil {
		return fmt.Errorf("writing API keys: %w", err)
	}
	defer os.Remove(tmp.Name())

	_, err = tmp.Write(append(raw, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("writing API keys: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("writing API keys: %w", err)
	}
	return nil
}
