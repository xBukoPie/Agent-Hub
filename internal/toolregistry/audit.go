package toolregistry

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const maxAuditRecordBytes = 64 * 1024

type AuditRecord struct {
	ID         string    `json:"id"`
	ExecutionID string   `json:"executionId,omitempty"`
	AgentID    string    `json:"agentId"`
	ToolID     string    `json:"toolId"`
	InputSHA256 string   `json:"inputSha256"`
	Status     string    `json:"status"`
	Reasons    []string  `json:"reasons,omitempty"`
	DurationMillis int64 `json:"durationMillis,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

type AuditStore struct {
	mu     sync.Mutex
	file   *os.File
	closed bool
	writeErr error
}

func OpenAuditStore(path string) (*AuditStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("tool audit path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create tool audit directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open tool audit log: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return nil, fmt.Errorf("restrict tool audit permissions: %w", err)
	}
	return &AuditStore{file: file}, nil
}

func (s *AuditStore) Append(record AuditRecord) error {
	if s == nil {
		return errors.New("tool audit store is unavailable")
	}
	if strings.TrimSpace(record.ID) == "" || skills.ValidateAgentID(record.AgentID) != nil ||
		!validToolID(record.ToolID) || len(record.InputSHA256) != 64 ||
		strings.TrimSpace(record.Status) == "" || record.OccurredAt.IsZero() {
		return errors.New("invalid tool audit record")
	}
	if _, err := hex.DecodeString(record.InputSHA256); err != nil {
		return errors.New("tool audit input digest must be a hexadecimal SHA-256 value")
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode tool audit record: %w", err)
	}
	if len(encoded) > maxAuditRecordBytes {
		return errors.New("tool audit record exceeds the 64 KiB limit")
	}
	encoded = append(encoded, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.file == nil {
		return errors.New("tool audit store is closed")
	}
	if s.writeErr != nil {
		return s.writeErr
	}
	written, err := s.file.Write(encoded)
	if err != nil {
		s.writeErr = err
		return fmt.Errorf("append tool audit record: %w", err)
	}
	if written != len(encoded) {
		s.writeErr = errors.New("short write to tool audit log")
		return s.writeErr
	}
	if err := s.file.Sync(); err != nil {
		s.writeErr = err
		return fmt.Errorf("sync tool audit log: %w", err)
	}
	return nil
}

func (s *AuditStore) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.file == nil {
		return nil
	}
	if err := s.file.Sync(); err != nil {
		_ = s.file.Close()
		return err
	}
	return s.file.Close()
}
