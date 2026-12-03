package agentruntime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const maxTaskHistoryRecords = 1000

var ErrTaskHistoryNotFound = errors.New("agent task history record not found")
var ErrTaskAlreadyExists = errors.New("agent task ID already exists and cannot be reused")

type TaskHistoryEvent struct {
	ID int64 `json:"id"`
	Status string `json:"status"`
	Message string `json:"message"`
	OccurredAt time.Time `json:"occurredAt"`
}

type TaskHistorySummary struct {
	TaskID string `json:"taskId"`
	AgentID string `json:"agentId"`
	AgentName string `json:"agentName"`
	ProviderID string `json:"providerId"`
	ModelID string `json:"modelId"`
	Task string `json:"task"`
	Status string `json:"status"`
	Message string `json:"message"`
	InputTokens int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	StartedAt time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type TaskHistoryRecord struct {
	TaskHistorySummary
	Output string `json:"output,omitempty"`
	PartialOutput string `json:"partialOutput,omitempty"`
	Skills []SkillActivation `json:"skills"`
	ToolExecutions []ToolExecutionSummary `json:"toolExecutions"`
	Events []TaskHistoryEvent `json:"events"`
}

type TaskHistoryStore struct {
	db *sql.DB
}

func OpenTaskHistoryStore(path string) (*TaskHistoryStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("agent task history database path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create agent task history directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open agent task history database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(err error) (*TaskHistoryStore, error) {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fail(fmt.Errorf("enable task history foreign keys: %w", err))
	}
	if _, err := db.Exec(`PRAGMA journal_mode = DELETE`); err != nil {
		return fail(fmt.Errorf("configure task history journal: %w", err))
	}
	if _, err := db.Exec(`PRAGMA synchronous = FULL`); err != nil {
		return fail(fmt.Errorf("configure task history durability: %w", err))
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS agent_tasks (
			task_id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL,
			agent_name TEXT NOT NULL,
			provider_id TEXT NOT NULL,
			model_id TEXT NOT NULL,
			task_text TEXT NOT NULL,
			status TEXT NOT NULL,
			message TEXT NOT NULL DEFAULT '',
			output TEXT NOT NULL DEFAULT '',
			partial_output TEXT NOT NULL DEFAULT '',
			skills_json TEXT NOT NULL DEFAULT '[]',
			tool_executions_json TEXT NOT NULL DEFAULT '[]',
			input_tokens INTEGER NOT NULL DEFAULT 0,
			output_tokens INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			started_at TEXT NOT NULL,
			finished_at TEXT NOT NULL DEFAULT '',
			approval_granted INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_tasks_updated ON agent_tasks(updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS agent_task_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL,
			status TEXT NOT NULL,
			message TEXT NOT NULL DEFAULT '',
			occurred_at TEXT NOT NULL,
			FOREIGN KEY(task_id) REFERENCES agent_tasks(task_id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_task_events_task ON agent_task_events(task_id, id)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fail(fmt.Errorf("initialize agent task history: %w", err))
		}
	}
	if err := ensureTaskHistoryColumn(db, "tool_executions_json"); err != nil {
		return fail(fmt.Errorf("migrate agent task tool trace history: %w", err))
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fail(fmt.Errorf("restrict agent task history permissions: %w", err))
	}
	return &TaskHistoryStore{db: db}, nil
}

func (s *TaskHistoryStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// StartOrResume persists the task before provider execution. A task may be
// resumed once only when its previous attempt stopped at approval_required.
func (s *TaskHistoryStore) StartOrResume(record TaskHistorySummary, consent bool) error {
	if s == nil || s.db == nil {
		return errors.New("agent task history is unavailable")
	}
	record.TaskID = strings.TrimSpace(record.TaskID)
	if record.TaskID == "" || len(record.TaskID) > maxTaskIDLength {
		return errors.New("a valid task ID is required for task history")
	}
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task history start: %w", err)
	}
	defer tx.Rollback()

	var agentID, agentName, providerID, modelID, taskText, status string
	var approvalGranted int
	err = tx.QueryRow(`SELECT agent_id,agent_name,provider_id,model_id,task_text,status,approval_granted
		FROM agent_tasks WHERE task_id=?`, record.TaskID).Scan(
		&agentID, &agentName, &providerID, &modelID, &taskText, &status, &approvalGranted,
	)
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM agent_tasks`).Scan(&count); err != nil {
			return fmt.Errorf("count agent task history records: %w", err)
		}
		if count >= maxTaskHistoryRecords {
			return fmt.Errorf("task history has reached its %d-record limit; delete older records before starting another task", maxTaskHistoryRecords)
		}
		_, err = tx.Exec(`INSERT INTO agent_tasks(
			task_id,agent_id,agent_name,provider_id,model_id,task_text,status,
			created_at,updated_at,started_at,approval_granted
		) VALUES(?,?,?,?,?,?,'running',?,?,?,?)`,
			record.TaskID, record.AgentID, record.AgentName, record.ProviderID, record.ModelID,
			record.Task, stamp, stamp, stamp, boolInt(consent),
		)
		if err != nil {
			return fmt.Errorf("create agent task history: %w", err)
		}
		if err := appendTaskEvent(tx, record.TaskID, "running", "Task started.", stamp); err != nil {
			return err
		}
	} else if err != nil {
		return fmt.Errorf("read existing agent task history: %w", err)
	} else {
		if agentID != record.AgentID || agentName != record.AgentName || providerID != record.ProviderID ||
			modelID != record.ModelID || taskText != record.Task {
			return errors.New("task ID is already associated with different task data")
		}
		if status != "approval_required" || !consent || approvalGranted != 0 {
			return ErrTaskAlreadyExists
		}
		_, err = tx.Exec(`UPDATE agent_tasks SET status='running',message='',updated_at=?,finished_at='',approval_granted=1 WHERE task_id=?`, stamp, record.TaskID)
		if err != nil {
			return fmt.Errorf("resume approved agent task: %w", err)
		}
		if err := appendTaskEvent(tx, record.TaskID, "running", "User approved the provider request; task resumed.", stamp); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit agent task start: %w", err)
	}
	return nil
}

func (s *TaskHistoryStore) Finish(taskID string, result TaskResult, runErr error) error {
	if s == nil || s.db == nil {
		return errors.New("agent task history is unavailable")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return errors.New("task ID is required")
	}
	status := historyStatus(result.Status, runErr)
	message := result.Message
	if runErr != nil {
		message = runErr.Error()
	}
	if message == "" && status == "completed" {
		message = "Task completed."
	}
	skillsJSON, err := json.Marshal(result.Skills)
	if err != nil {
		return fmt.Errorf("encode task skill provenance: %w", err)
	}
	toolExecutionsJSON, err := json.Marshal(result.ToolExecutions)
	if err != nil {
		return fmt.Errorf("encode task tool execution trace: %w", err)
	}
	now := time.Now().UTC()
	finished := result.FinishedAt
	if finished.IsZero() {
		finished = now
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task history completion: %w", err)
	}
	defer tx.Rollback()
	update, err := tx.Exec(`UPDATE agent_tasks SET provider_id=CASE WHEN ? <> '' THEN ? ELSE provider_id END,
		model_id=CASE WHEN ? <> '' THEN ? ELSE model_id END,
		status=?,message=?,output=?,partial_output=?,
		skills_json=?,tool_executions_json=?,input_tokens=?,output_tokens=?,updated_at=?,finished_at=?
		WHERE task_id=? AND status='running'`,
		result.ProviderID, result.ProviderID, result.ModelID, result.ModelID,
		status, message, result.Output, result.PartialOutput, string(skillsJSON), string(toolExecutionsJSON),
		result.InputTokens, result.OutputTokens, now.Format(time.RFC3339Nano),
		finished.UTC().Format(time.RFC3339Nano), taskID,
	)
	if err != nil {
		return fmt.Errorf("save agent task result: %w", err)
	}
	affected, err := update.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrTaskHistoryNotFound
	}
	if err := appendTaskEvent(tx, taskID, status, message, now.Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit agent task result: %w", err)
	}
	return nil
}

func (s *TaskHistoryStore) List(limit, offset int) ([]TaskHistorySummary, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("agent task history is unavailable")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 { offset = 0 }
	rows, err := s.db.Query(`SELECT task_id,agent_id,agent_name,provider_id,model_id,substr(task_text,1,240),status,message,
		input_tokens,output_tokens,created_at,updated_at,started_at,finished_at
		FROM agent_tasks ORDER BY julianday(updated_at) DESC, rowid DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list agent task history: %w", err)
	}
	defer rows.Close()
	items := make([]TaskHistorySummary, 0)
	for rows.Next() {
		item, err := scanTaskSummary(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *TaskHistoryStore) Get(taskID string) (TaskHistoryRecord, error) {
	if s == nil || s.db == nil {
		return TaskHistoryRecord{}, errors.New("agent task history is unavailable")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return TaskHistoryRecord{}, ErrTaskHistoryNotFound
	}
	row := s.db.QueryRow(`SELECT task_id,agent_id,agent_name,provider_id,model_id,task_text,status,message,
		input_tokens,output_tokens,created_at,updated_at,started_at,finished_at,output,partial_output,skills_json,tool_executions_json
		FROM agent_tasks WHERE task_id=?`, taskID)
	var item TaskHistoryRecord
	var created, updated, started, finished, skillsJSON, toolExecutionsJSON string
	err := row.Scan(
		&item.TaskID, &item.AgentID, &item.AgentName, &item.ProviderID, &item.ModelID, &item.Task,
		&item.Status, &item.Message, &item.InputTokens, &item.OutputTokens,
		&created, &updated, &started, &finished, &item.Output, &item.PartialOutput, &skillsJSON, &toolExecutionsJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return TaskHistoryRecord{}, ErrTaskHistoryNotFound
	}
	if err != nil {
		return TaskHistoryRecord{}, fmt.Errorf("load agent task history: %w", err)
	}
	if item.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil { return TaskHistoryRecord{}, err }
	if item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil { return TaskHistoryRecord{}, err }
	if item.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil { return TaskHistoryRecord{}, err }
	if finished != "" {
		parsed, parseErr := time.Parse(time.RFC3339Nano, finished)
		if parseErr != nil { return TaskHistoryRecord{}, parseErr }
		item.FinishedAt = &parsed
	}
	if err := json.Unmarshal([]byte(skillsJSON), &item.Skills); err != nil {
		return TaskHistoryRecord{}, fmt.Errorf("decode task skill provenance: %w", err)
	}
	if item.Skills == nil { item.Skills = []SkillActivation{} }
	if err := json.Unmarshal([]byte(toolExecutionsJSON), &item.ToolExecutions); err != nil {
		return TaskHistoryRecord{}, fmt.Errorf("decode task tool execution trace: %w", err)
	}
	if item.ToolExecutions == nil { item.ToolExecutions = []ToolExecutionSummary{} }
	item.Events, err = s.listEvents(taskID)
	if err != nil { return TaskHistoryRecord{}, err }
	return item, nil
}

func (s *TaskHistoryStore) Delete(taskID string) error {
	if s == nil || s.db == nil {
		return errors.New("agent task history is unavailable")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" { return ErrTaskHistoryNotFound }
	tx, err := s.db.Begin()
	if err != nil { return fmt.Errorf("begin task history deletion: %w", err) }
	defer tx.Rollback()
	var status string
	err = tx.QueryRow(`SELECT status FROM agent_tasks WHERE task_id=?`, taskID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) { return ErrTaskHistoryNotFound }
	if err != nil { return fmt.Errorf("read task status before deletion: %w", err) }
	if status == "running" || status == "approval_required" { return ErrTaskAlreadyRunning }
	if _, err := tx.Exec(`DELETE FROM agent_tasks WHERE task_id=?`, taskID); err != nil {
		return fmt.Errorf("delete agent task history: %w", err)
	}
	return tx.Commit()
}

// RecoverInterrupted marks running tasks and pending tool approvals interrupted after an unclean shutdown.
// It never contacts a provider or attempts to resume generation.
// RecoverInterrupted marks in-flight tasks and pending tool approvals interrupted.
// Provider-consent pauses remain resumable because they have not started inference.
func (s *TaskHistoryStore) RecoverInterrupted() error {
	if s == nil || s.db == nil {
		return errors.New("agent task history is unavailable")
	}
	rows, err := s.db.Query(`SELECT task_id,status,tool_executions_json FROM agent_tasks WHERE status IN ('running','approval_required')`)
	if err != nil { return fmt.Errorf("find interrupted agent tasks: %w", err) }
	type interruptedTask struct { id string; status string; tools string }
	var candidates []interruptedTask
	for rows.Next() {
		var item interruptedTask
		if err := rows.Scan(&item.id, &item.status, &item.tools); err != nil { rows.Close(); return err }
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil { rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	var ids []string
	for _, item := range candidates {
		if item.status == "running" || hasPendingToolApproval(item.tools) {
			ids = append(ids, item.id)
		}
	}
	if len(ids) == 0 { return nil }
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, id := range ids {
		message := "Application closed before this task completed."
		if _, err := tx.Exec(`UPDATE agent_tasks SET status='interrupted',message=?,updated_at=?,finished_at=? WHERE task_id=? AND status IN ('running','approval_required')`, message, now, now, id); err != nil {
			return fmt.Errorf("mark interrupted agent task: %w", err)
		}
		if err := appendTaskEvent(tx, id, "interrupted", message, now); err != nil { return err }
	}
	return tx.Commit()
}

func hasPendingToolApproval(encoded string) bool {
	var executions []ToolExecutionSummary
	if err := json.Unmarshal([]byte(encoded), &executions); err != nil { return true }
	for _, execution := range executions {
		if execution.Status == "approval_required" { return true }
	}
	return false
}

func (s *TaskHistoryStore) listEvents(taskID string) ([]TaskHistoryEvent, error) {
	rows, err := s.db.Query(`SELECT id,status,message,occurred_at FROM agent_task_events WHERE task_id=? ORDER BY id ASC`, taskID)
	if err != nil { return nil, err }
	defer rows.Close()
	events := make([]TaskHistoryEvent, 0)
	for rows.Next() {
		var item TaskHistoryEvent
		var at string
		if err := rows.Scan(&item.ID, &item.Status, &item.Message, &at); err != nil { return nil, err }
		item.OccurredAt, err = time.Parse(time.RFC3339Nano, at)
		if err != nil { return nil, err }
		events = append(events, item)
	}
	return events, rows.Err()
}

type taskSummaryScanner interface {
	Scan(dest ...any) error
}

func scanTaskSummary(row taskSummaryScanner) (TaskHistorySummary, error) {
	var item TaskHistorySummary
	var created, updated, started, finished string
	err := row.Scan(&item.TaskID,&item.AgentID,&item.AgentName,&item.ProviderID,&item.ModelID,&item.Task,
		&item.Status,&item.Message,&item.InputTokens,&item.OutputTokens,&created,&updated,&started,&finished)
	if err != nil { return TaskHistorySummary{}, err }
	if item.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil { return TaskHistorySummary{}, err }
	if item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil { return TaskHistorySummary{}, err }
	if item.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil { return TaskHistorySummary{}, err }
	if finished != "" {
		parsed, parseErr := time.Parse(time.RFC3339Nano, finished)
		if parseErr != nil { return TaskHistorySummary{}, parseErr }
		item.FinishedAt = &parsed
	}
	return item, nil
}


func ensureTaskHistoryColumn(db *sql.DB, columnName string) error {
	rows, err := db.Query("PRAGMA table_info(agent_tasks)")
	if err != nil { return err }
	found := false
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		if name == columnName { found = true }
	}
	if err := rows.Err(); err != nil { rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if found { return nil }
	_, err = db.Exec("ALTER TABLE agent_tasks ADD COLUMN tool_executions_json TEXT NOT NULL DEFAULT '[]'")
	return err
}

func appendTaskEvent(tx *sql.Tx, taskID, status, message, occurredAt string) error {
	_, err := tx.Exec(`INSERT INTO agent_task_events(task_id,status,message,occurred_at) VALUES(?,?,?,?)`, taskID,status,message,occurredAt)
	if err != nil { return fmt.Errorf("append agent task lifecycle event: %w", err) }
	return nil
}

func historyStatus(providerStatus string, runErr error) string {
	if runErr != nil { return "failed" }
	switch providerStatus {
	case "generated": return "completed"
	case "approval_required": return "approval_required"
	case "blocked": return "blocked"
	case "cancelled": return "cancelled"
	default: return "failed"
	}
}

func boolInt(value bool) int {
	if value { return 1 }
	return 0
}
