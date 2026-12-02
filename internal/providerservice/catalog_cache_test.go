package providerservice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

func TestProviderModelCatalogIsCachedAndInvalidated(t *testing.T) {
	firstRequests := 0
	firstServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		firstRequests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-first"}]}`))
	}))
	defer firstServer.Close()

	secondRequests := 0
	secondServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		secondRequests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-second"}]}`))
	}))
	defer secondServer.Close()

	credentials := memoryCredentials{"test": "initial-key"}
	service := New(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		credentials,
		nil,
	)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProvider(SaveProviderInput{
		ID: "test", Name: "Test", BaseURL: firstServer.URL + "/v1", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		models, err := service.ListProviderModels("test")
		if err != nil || len(models) != 1 || models[0].Ref.ID != "model-first" {
			t.Fatalf("cached model listing %d = %#v, %v", i, models, err)
		}
	}
	if firstRequests != 1 {
		t.Fatalf("first provider received %d catalog requests, want 1", firstRequests)
	}

	// Credential rotation changes the fingerprint and forces a new discovery.
	credentials["test"] = "rotated-key"
	if _, err := service.ListProviderModels("test"); err != nil {
		t.Fatalf("model listing after credential rotation: %v", err)
	}
	if firstRequests != 2 {
		t.Fatalf("credential rotation left the cache active; requests = %d, want 2", firstRequests)
	}

	// An explicit connection test must refresh the catalog instead of trusting
	// a possibly stale cache entry.
	if result := service.TestProviderConnection("test"); result.Status != "connected" {
		t.Fatalf("connection test = %#v", result)
	}
	if firstRequests != 3 {
		t.Fatalf("connection test made %d catalog requests, want 3", firstRequests)
	}

	// Saving changed provider configuration invalidates its previous catalog.
	if _, err := service.SaveProvider(SaveProviderInput{
		ID: "test", Name: "Test Updated", BaseURL: secondServer.URL + "/v1", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	models, err := service.ListProviderModels("test")
	if err != nil || len(models) != 1 || models[0].Ref.ID != "model-second" {
		t.Fatalf("model listing after provider update = %#v, %v", models, err)
	}
	if secondRequests != 1 {
		t.Fatalf("updated provider received %d catalog requests, want 1", secondRequests)
	}

	// Enable/disable changes also invalidate the cache.
	if err := service.SetProviderEnabled("test", false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListProviderModels("test"); err == nil {
		t.Fatal("disabled provider unexpectedly returned cached models")
	}
	if err := service.SetProviderEnabled("test", true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListProviderModels("test"); err != nil {
		t.Fatalf("model listing after re-enabling provider: %v", err)
	}
	if secondRequests != 2 {
		t.Fatalf("re-enabled provider received %d catalog requests, want 2", secondRequests)
	}
}
