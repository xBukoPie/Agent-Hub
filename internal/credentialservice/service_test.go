package credentialservice

import (
	"context"
	"errors"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/credentials"
)

type testStore map[string]string

func (s testStore) Set(_ context.Context, id, secret string) error {
	if _, err := credentials.TargetName(id); err != nil { return err }
	if secret == "" { return credentials.ErrInvalidSecret }
	s[id] = secret
	return nil
}
func (s testStore) Get(_ context.Context, id string) (string, error) {
	value, ok := s[id]
	if !ok { return "", credentials.ErrNotFound }
	return value, nil
}
func (s testStore) Delete(_ context.Context, id string) error {
	delete(s, id)
	return nil
}

func TestCredentialLifecycleDoesNotReturnSecret(t *testing.T) {
	store := testStore{}
	service := New(store, nil)

	if err := service.SaveProviderCredential("provider-a", "top-secret-value"); err != nil {
		t.Fatalf("SaveProviderCredential() error = %v", err)
	}
	has, err := service.HasProviderCredential("provider-a")
	if err != nil || !has { t.Fatalf("HasProviderCredential() = %v, %v", has, err) }

	if err := service.DeleteProviderCredential("provider-a"); err != nil {
		t.Fatalf("DeleteProviderCredential() error = %v", err)
	}
	has, err = service.HasProviderCredential("provider-a")
	if err != nil || has { t.Fatalf("HasProviderCredential() after delete = %v, %v", has, err) }
}

func TestCredentialServicePropagatesStorageFailure(t *testing.T) {
	service := New(failingStore{}, nil)
	if err := service.SaveProviderCredential("provider-a", "secret"); err == nil {
		t.Fatal("SaveProviderCredential() expected error")
	}
	if _, err := service.HasProviderCredential("provider-a"); err == nil {
		t.Fatal("HasProviderCredential() expected error")
	}
	if err := service.DeleteProviderCredential("provider-a"); err == nil {
		t.Fatal("DeleteProviderCredential() expected error")
	}
}

type failingStore struct{}
func (failingStore) Set(context.Context, string, string) error { return errors.New("store failure") }
func (failingStore) Get(context.Context, string) (string, error) { return "", errors.New("store failure") }
func (failingStore) Delete(context.Context, string) error { return errors.New("store failure") }
