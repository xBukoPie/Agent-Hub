package providerservice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"

	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

func TestProviderModelCatalogPersistsAcrossServiceRestart(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" { http.NotFound(w, r); return }
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-persisted"}]}`))
	}))
	defer server.Close()

	configPath := filepath.Join(t.TempDir(), "providers.json")
	credentials := memoryCredentials{"persistent": "stable-key"}
	first := New(providerconfig.NewStore(configPath), credentials, nil)
	if err := first.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := first.SaveProvider(SaveProviderInput{ID:"persistent", Name:"Persistent", BaseURL:server.URL+"/v1", Enabled:true}); err != nil { t.Fatal(err) }
	if _, err := first.ListProviderModels("persistent"); err != nil { t.Fatal(err) }
	if requests.Load() != 1 { t.Fatalf("initial discovery requests = %d, want 1", requests.Load()) }

	second := New(providerconfig.NewStore(configPath), credentials, nil)
	if err := second.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	models, err := second.ListProviderModels("persistent")
	if err != nil || len(models) != 1 || models[0].Ref.ID != "model-persisted" {
		t.Fatalf("restored catalog = %#v, %v", models, err)
	}
	if requests.Load() != 1 {
		t.Fatalf("application restart unexpectedly rediscovered models: requests = %d", requests.Load())
	}
}

func TestFailedExplicitRefreshPreservesPreviouslyCachedCatalog(t *testing.T) {
	var requests atomic.Int32
	fail := atomic.Bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" { http.NotFound(w, r); return }
		requests.Add(1)
		if fail.Load() { http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable); return }
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"last-known-model"}]}`))
	}))
	defer server.Close()
	service := New(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID:"provider", Name:"Provider", BaseURL:server.URL+"/v1", Enabled:true}); err != nil { t.Fatal(err) }
	if models, err := service.ListProviderModels("provider"); err != nil || len(models) != 1 { t.Fatalf("initial catalog = %#v, %v", models, err) }
	fail.Store(true)
	if _, err := service.RefreshProviderModels("provider"); err == nil { t.Fatal("explicit refresh should report the provider failure") }
	models, err := service.ListProviderModels("provider")
	if err != nil || len(models) != 1 || models[0].Ref.ID != "last-known-model" {
		t.Fatalf("failed refresh should preserve last-known catalog: %#v, %v", models, err)
	}
	if requests.Load() != 2 { t.Fatalf("provider requests = %d, want initial discovery plus explicit refresh", requests.Load()) }
}

func TestProviderModelCatalogIsCachedAndInvalidated(t *testing.T) {
	var firstRequests atomic.Int32
	firstServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		firstRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-first"}]}`))
	}))
	defer firstServer.Close()

	var secondRequests atomic.Int32
	secondServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		secondRequests.Add(1)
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
	if firstRequests.Load() != 1 {
		t.Fatalf("first provider received %d catalog requests, want 1", firstRequests.Load())
	}

	// Credential rotation changes the fingerprint and forces a new discovery.
	credentials["test"] = "rotated-key"
	if _, err := service.ListProviderModels("test"); err != nil {
		t.Fatalf("model listing after credential rotation: %v", err)
	}
	if firstRequests.Load() != 2 {
		t.Fatalf("credential rotation left the cache active; requests = %d, want 2", firstRequests.Load())
	}

	// An explicit connection test must refresh the catalog instead of trusting
	// a possibly stale cache entry.
	if result := service.TestProviderConnection("test"); result.Status != "connected" {
		t.Fatalf("connection test = %#v", result)
	}
	if firstRequests.Load() != 3 {
		t.Fatalf("connection test made %d catalog requests, want 3", firstRequests.Load())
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
	if secondRequests.Load() != 1 {
		t.Fatalf("updated provider received %d catalog requests, want 1", secondRequests.Load())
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
	if secondRequests.Load() != 2 {
		t.Fatalf("re-enabled provider received %d catalog requests, want 2", secondRequests.Load())
	}
}

func TestRuntimeModelStatusPersistsAcrossRestart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" { http.NotFound(w, r); return }
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-runtime-status"}]}`))
	}))
	defer server.Close()

	configPath := filepath.Join(t.TempDir(), "providers.json")
	credentials := memoryCredentials{"status-provider": "stable-key"}
	first := New(providerconfig.NewStore(configPath), credentials, nil)
	if err := first.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := first.SaveProvider(SaveProviderInput{ID:"status-provider", Name:"Status Provider", BaseURL:server.URL+"/v1", Enabled:true}); err != nil { t.Fatal(err) }
	if _, err := first.ListProviderModels("status-provider"); err != nil { t.Fatal(err) }
	if err := first.updateModelStatus("status-provider", "model-runtime-status", modelgateway.ModelStatusExhausted); err != nil { t.Fatal(err) }

	second := New(providerconfig.NewStore(configPath), credentials, nil)
	if err := second.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	models, err := second.ListProviderModels("status-provider")
	if err != nil { t.Fatal(err) }
	if len(models) != 1 { t.Fatalf("restored catalog has %d models, want 1", len(models)) }
	if models[0].Status != modelgateway.ModelStatusExhausted { t.Fatalf("restored status = %q, want exhausted", models[0].Status) }
	if models[0].Availability != modelgateway.AvailabilityUnknown { t.Fatalf("restored availability = %q, want unknown for runtime exhaustion", models[0].Availability) }
}
