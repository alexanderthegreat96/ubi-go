package apikeys

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(filepath.Join(t.TempDir(), "data", "api-keys.json"))
}

func TestStore_AddValidateRemove(t *testing.T) {
	s := newTestStore(t)
	a, err := s.Add("bot-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Add("bot-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Key) != keyBytes*2 || a.Key == b.Key {
		t.Fatalf("unexpected keys %q and %q", a.Key, b.Key)
	}

	if err := s.Remove("bot-a"); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{a.Key: false, b.Key: true, "": false, "wrong": false} {
		if got, err := s.Valid(key); err != nil || got != want {
			t.Errorf("Valid(%q) = %v, %v; want %v", key, got, err, want)
		}
	}
}

func TestStore_RejectsBadNames(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Add("bot"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "bot", "has space", "line\nbreak", strings.Repeat("a", 65)} {
		if _, err := s.Add(name); err == nil {
			t.Errorf("Add(%q) succeeded, want an error", name)
		}
	}
	if err := s.Remove("missing"); err == nil {
		t.Error("removing an unknown key succeeded, want an error")
	}
}

func TestStore_EmptyStoredKeyNeverMatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	if err := os.WriteFile(path, []byte(`[{"name":"blank","key":""}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if ok, err := NewStore(path).Valid(""); ok || err != nil {
		t.Errorf("Valid(\"\") = %v, %v; want false, nil", ok, err)
	}
}

func TestStore_CorruptFileIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewStore(path)
	if _, err := s.Add("bot"); err == nil {
		t.Error("Add succeeded on a corrupt file, want an error")
	}
	if ok, err := s.Valid("x"); ok || err == nil {
		t.Errorf("Valid = %v, %v; want false and an error", ok, err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{broken" {
		t.Errorf("corrupt file was changed to %q", raw)
	}
}

func TestRunCLI(t *testing.T) {
	s := newTestStore(t)
	steps := []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"list"}, 0, "No API keys found"},
		{[]string{"add", "bot"}, 0, `Created API key "bot"`},
		{[]string{"add", "bot"}, 1, "already exists"},
		{[]string{"add", ""}, 1, "name is required"},
		{[]string{"list"}, 0, "bot  "},
		{[]string{"remove", "bot"}, 0, `Removed API key "bot"`},
		{[]string{"remove", "bot"}, 1, "no API key named"},
		{[]string{"add"}, 2, "Usage:"},
		{nil, 2, "Usage:"},
	}
	for _, step := range steps {
		var stdout, stderr bytes.Buffer
		code := RunCLI(step.args, s, &stdout, &stderr)
		out := &stdout
		if step.code != 0 {
			out = &stderr
		}
		if code != step.code || !strings.Contains(out.String(), step.out) {
			t.Errorf("%q: exit %d, output %q; want exit %d and %q", step.args, code, out, step.code, step.out)
		}
	}
}
