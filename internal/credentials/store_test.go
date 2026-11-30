package credentials

import (
	"context"
	"errors"
	"testing"
)

type memoryStore map[string]string

func (m memoryStore) Set(_ context.Context, id, secret string) error {
	target, err := TargetName(id)
	if err != nil { return err }
	if err := validateSecret(secret); err != nil { return err }
	m[target] = secret
	return nil
}
func (m memoryStore) Get(_ context.Context, id string) (string, error) {
	target, err := TargetName(id)
	if err != nil { return "", err }
	value, ok := m[target]
	if !ok { return "", ErrNotFound }
	return value, nil
}
func (m memoryStore) Delete(_ context.Context, id string) error {
	target, err := TargetName(id)
	if err != nil { return err }
	delete(m, target)
	return nil
}

func TestTargetNameIsApplicationScoped(t *testing.T) {
	got, err := TargetName("provider.example-1")
	if err != nil { t.Fatal(err) }
	if got != "AgentHub/provider/provider.example-1/api-key" { t.Fatalf("TargetName() = %q", got) }
}

func TestTargetNameRejectsUnsafeProviderIDs(t *testing.T) {
	for _, id := range []string{"", "../other", "has space", "provider/name", "-starts-with-dash"} {
		if _, err := TargetName(id); !errors.Is(err, ErrInvalidProviderID) {
			t.Errorf("TargetName(%q) error = %v", id, err)
		}
	}
}

func TestKeySourceRetrievesProviderCredential(t *testing.T) {
	store := memoryStore{}
	if err := store.Set(context.Background(), "provider-a", "secret-value"); err != nil { t.Fatal(err) }
	key, err := (KeySource{Store: store, ProviderID: "provider-a"}).APIKey(context.Background())
	if err != nil { t.Fatal(err) }
	if key != "secret-value" { t.Fatalf("APIKey() = %q", key) }
}

func TestKeySourceDoesNotHideMissingCredential(t *testing.T) {
	_, err := (KeySource{Store: memoryStore{}, ProviderID: "missing"}).APIKey(context.Background())
	if !errors.Is(err, ErrNotFound) { t.Fatalf("APIKey() error = %v", err) }
}

func TestSecretValidation(t *testing.T) {
	if err := validateSecret("  "); !errors.Is(err, ErrInvalidSecret) { t.Fatalf("blank secret error = %v", err) }
	if err := validateSecret(string(make([]byte, maxCredentialBytes+1))); !errors.Is(err, ErrInvalidSecret) { t.Fatalf("oversized secret error = %v", err) }
	if err := validateSecret("valid-token"); err != nil { t.Fatalf("valid secret error = %v", err) }
}

func TestUnsupportedStoreReturnsUnavailable(t *testing.T) {
	if err := (UnsupportedStore{}).Set(context.Background(), "provider", "secret"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Set() error = %v", err)
	}
}
