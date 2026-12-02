package toolregistry

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAuditStoreAppendsDurableStructuredRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool-audit.jsonl")
	store, err := OpenAuditStore(path)
	if err != nil { t.Fatal(err) }
	record := AuditRecord{
		ID: "audit-1", AgentID: "agent-a", ToolID: "text.echo",
		InputSHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Status: "approval_required", Reasons: []string{"tool-requires-approval"},
		OccurredAt: time.Now().UTC(),
	}
	if err := store.Append(record); err != nil { t.Fatal(err) }
	if err := store.Close(); err != nil { t.Fatal(err) }

	file, err := os.Open(path)
	if err != nil { t.Fatal(err) }
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if !scanner.Scan() { t.Fatal("expected one audit record") }
	var got AuditRecord
	if err := json.Unmarshal(scanner.Bytes(), &got); err != nil { t.Fatal(err) }
	if got.ID != record.ID || got.ToolID != record.ToolID || got.Status != record.Status {
		t.Fatalf("unexpected audit record: %#v", got)
	}
	if scanner.Scan() { t.Fatal("expected exactly one audit record") }
}
