package agentruntime

import (
	"errors"
	"strings"
	"time"
)

func (s *TaskHistoryStore) ResumeToolApproval(taskID string) error {
	if s == nil || s.db == nil { return errors.New("agent task history is unavailable") }
	taskID = strings.TrimSpace(taskID)
	if taskID == "" { return ErrTaskHistoryNotFound }
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	update, err := tx.Exec(`UPDATE agent_tasks SET status='running',message='',updated_at=?,finished_at='' WHERE task_id=? AND status='approval_required'`, now, taskID)
	if err != nil { return err }
	affected, err := update.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return errors.New("task is not waiting for tool approval") }
	if err := appendTaskEvent(tx, taskID, "running", "User approved the pending tool call; the original task resumed.", now); err != nil { return err }
	return tx.Commit()
}

func (s *TaskHistoryStore) RejectToolApproval(taskID string) error {
	if s == nil || s.db == nil { return errors.New("agent task history is unavailable") }
	taskID = strings.TrimSpace(taskID)
	if taskID == "" { return ErrTaskHistoryNotFound }
	now := time.Now().UTC().Format(time.RFC3339Nano)
	message := "User rejected the pending tool call. The tool was not executed."
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	update, err := tx.Exec(`UPDATE agent_tasks SET status='blocked',message=?,updated_at=?,finished_at=? WHERE task_id=? AND status='approval_required'`, message, now, now, taskID)
	if err != nil { return err }
	affected, err := update.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return errors.New("task is not waiting for tool approval") }
	if err := appendTaskEvent(tx, taskID, "blocked", message, now); err != nil { return err }
	return tx.Commit()
}

// CancelAwaitingApproval closes either a provider-consent or tool-approval
// pause without invoking a provider or tool.
func (s *TaskHistoryStore) CancelAwaitingApproval(taskID string) error {
	if s == nil || s.db == nil { return errors.New("agent task history is unavailable") }
	taskID = strings.TrimSpace(taskID)
	if taskID == "" { return ErrTaskHistoryNotFound }
	now := time.Now().UTC().Format(time.RFC3339Nano)
	message := "Task cancelled while waiting for approval."
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	update, err := tx.Exec(`UPDATE agent_tasks SET status='cancelled',message=?,updated_at=?,finished_at=? WHERE task_id=? AND status='approval_required'`, message, now, now, taskID)
	if err != nil { return err }
	affected, err := update.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return errors.New("task is not waiting for approval") }
	if err := appendTaskEvent(tx, taskID, "cancelled", message, now); err != nil { return err }
	return tx.Commit()
}
