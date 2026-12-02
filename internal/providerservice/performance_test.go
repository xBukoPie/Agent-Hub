package providerservice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func TestGenerateChatRecordsObservedSuccessAndFailure(t *testing.T) {
	requestNumber := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestNumber++
		if r.URL.Path != "/v1/chat/completions" { http.NotFound(w,r); return }
		// Keep latency assertions deterministic on platforms with coarse clock resolution.
		time.Sleep(5 * time.Millisecond)
		if requestNumber == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"temporary provider failure"}}`))
	}))
	defer server.Close()

	ledger := usageledger.New()
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),
		memoryCredentials{}, nil, ledger, executionpolicy.Default(),
	)
	if err:=service.ServiceStartup(context.Background(),application.ServiceOptions{}); err!=nil { t.Fatal(err) }
	if _,err:=service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err!=nil { t.Fatal(err) }

	messages:=[]modelgateway.Message{{Role:modelgateway.RoleUser,Content:"hello"}}
	success:=service.GenerateChat(context.Background(),"test","model-a",messages,true)
	if success.Status!="generated" { t.Fatalf("success result = %#v",success) }
	failure:=service.GenerateChat(context.Background(),"test","model-a",messages,true)
	if failure.Status=="generated" { t.Fatalf("failure result = %#v",failure) }

	performance,err:=ledger.ModelPerformance(time.Time{},time.Time{})
	if err!=nil { t.Fatal(err) }
	if len(performance)!=1 { t.Fatalf("performance = %#v",performance) }
	p:=performance[0]
	if p.Requests!=2 || p.Successes!=1 || p.Failures!=1 || p.Reliability!=0.5 || p.AverageLatencyMillis<=0 {
		t.Fatalf("observed performance = %#v",p)
	}
}
