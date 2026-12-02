package toolregistry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func TestServiceAuthorizesAndAuditsWithoutExecutingTool(t *testing.T) {
	registry := NewRegistry()
	definition := testToolDefinition()
	executed := false
	if err := Register[echoInput, echoInput](registry, definition, func(input echoInput) error { if input.Text == "" { return errors.New("text is required") }; return nil }, func(_ context.Context, input echoInput) (echoInput, error) {
		executed = true
		return input, nil
	}); err != nil { t.Fatal(err) }

	dir := t.TempDir()
	permissions, err := OpenPermissionStore(filepath.Join(dir, "tool-permissions.json"))
	if err != nil { t.Fatal(err) }
	audit, err := OpenAuditStore(filepath.Join(dir, "tool-audit.jsonl"))
	if err != nil { t.Fatal(err) }
	defer audit.Close()

	service := NewService(registry, permissions, usageledger.New(), audit, executionpolicy.Default)
	decision, err := service.AuthorizeToolCall("agent-a", "text.echo", `{"text":"hello"}`, true)
	if err != nil { t.Fatal(err) }
	if decision.Status != "blocked" { t.Fatalf("missing permission should block: %#v", decision) }

	if err := service.SetAgentToolPermission("agent-a", "text.echo", true); err != nil { t.Fatal(err) }
	decision, err = service.AuthorizeToolCall("agent-a", "text.echo", `{"text":"hello"}`, false)
	if err != nil { t.Fatal(err) }
	if decision.Status != "approval_required" { t.Fatalf("expected approval gate: %#v", decision) }
	decision, err = service.AuthorizeToolCall("agent-a", "text.echo", `{"text":"hello"}`, true)
	if err != nil { t.Fatal(err) }
	if decision.Status != "authorized" { t.Fatalf("expected authorized preflight: %#v", decision) }
	if executed { t.Fatal("authorization preflight must never invoke the tool handler") }

	grants, err := service.GetAgentToolPermissions("agent-a")
	if err != nil || len(grants) != 1 || grants[0] != "text.echo" {
		t.Fatalf("unexpected agent grants: %#v, %v", grants, err)
	}
	if got := len(service.ListTools()); got != 1 { t.Fatalf("expected one tool in catalog, got %d", got) }

	if err := audit.file.Sync(); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(filepath.Join(dir, "tool-audit.jsonl"))
	if err != nil { t.Fatal(err) }
	lineCount := 0
	for _, char := range data { if char == '\n' { lineCount++ } }
	if lineCount != 3 { t.Fatalf("expected three audit records, got %d: %s", lineCount, string(data)) }
	auditLines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	var last AuditRecord
	if err := json.Unmarshal(auditLines[len(auditLines)-1], &last); err != nil { t.Fatal(err) }
	if last.Status != "authorized" { t.Fatalf("last audit event should be authorized: %#v", last) }
}
