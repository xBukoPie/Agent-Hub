package projectstore

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ExecutionAssociations stores organizational links only. These rows do not
// grant task or run access to Project Knowledge, Vaults, tools, or credentials.
type ExecutionAssociations struct {
	AgentTaskIDs []string `json:"agentTaskIds"`
	SwarmRunIDs  []string `json:"swarmRunIds"`
}

func (s *Store) ensureExecutionAssociationTables() error {
	if s == nil || s.db == nil { return errors.New("project store is unavailable") }
	statements := []string{
		`CREATE TABLE IF NOT EXISTS project_agent_tasks (
			project_id TEXT NOT NULL, task_id TEXT NOT NULL, created_at TEXT NOT NULL,
			PRIMARY KEY(project_id, task_id),
			FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_project_agent_tasks_task ON project_agent_tasks(task_id)`,
		`CREATE TABLE IF NOT EXISTS project_swarm_runs (
			project_id TEXT NOT NULL, run_id TEXT NOT NULL, created_at TEXT NOT NULL,
			PRIMARY KEY(project_id, run_id),
			FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_project_swarm_runs_run ON project_swarm_runs(run_id)`,
	}
	for _, statement := range statements {
		if _, err := s.db.Exec(statement); err != nil { return fmt.Errorf("initialize Project execution associations: %w", err) }
	}
	return nil
}

func (s *Store) AddAgentTask(projectID, taskID string) error {
	return s.addExecutionAssociation("project_agent_tasks", projectID, taskID)
}

func (s *Store) RemoveAgentTask(projectID, taskID string) error {
	return s.removeExecutionAssociation("project_agent_tasks", projectID, taskID)
}

func (s *Store) AddSwarmRun(projectID, runID string) error {
	return s.addExecutionAssociation("project_swarm_runs", projectID, runID)
}

func (s *Store) RemoveSwarmRun(projectID, runID string) error {
	return s.removeExecutionAssociation("project_swarm_runs", projectID, runID)
}

func (s *Store) ExecutionAssociations(projectID string) (ExecutionAssociations, error) {
	if err := s.ensureExecutionAssociationTables(); err != nil { return ExecutionAssociations{}, err }
	if _, err := s.Get(projectID); err != nil { return ExecutionAssociations{}, err }
	result := ExecutionAssociations{AgentTaskIDs: []string{}, SwarmRunIDs: []string{}}
	for _, item := range []struct{ table, column string; target *[]string }{
		{"project_agent_tasks", "task_id", &result.AgentTaskIDs},
		{"project_swarm_runs", "run_id", &result.SwarmRunIDs},
	} {
		rows, err := s.db.Query(fmt.Sprintf("SELECT %s FROM %s WHERE project_id=? ORDER BY created_at,%s", item.column, item.table, item.column), projectID)
		if err != nil { return ExecutionAssociations{}, err }
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil { rows.Close(); return ExecutionAssociations{}, err }
			*item.target = append(*item.target, id)
		}
		if err := rows.Err(); err != nil { rows.Close(); return ExecutionAssociations{}, err }
		if err := rows.Close(); err != nil { return ExecutionAssociations{}, err }
	}
	return result, nil
}

func (s *Store) addExecutionAssociation(table, projectID, targetID string) error {
	if err := s.ensureExecutionAssociationTables(); err != nil { return err }
	projectID, targetID = strings.TrimSpace(projectID), strings.TrimSpace(targetID)
	if projectID == "" || targetID == "" { return errors.New("project and execution record IDs are required") }
	project, err := s.Get(projectID)
	if err != nil { return err }
	if project.ArchivedAt != nil { return errors.New("restore the project before adding execution associations") }
	column := executionAssociationColumn(table)
	if column == "" { return errors.New("unsupported execution association") }
	_, err = s.db.Exec(fmt.Sprintf("INSERT INTO %s(project_id,%s,created_at) VALUES(?,?,?) ON CONFLICT(project_id,%s) DO NOTHING", table, column, column), projectID, targetID, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil { return fmt.Errorf("add Project execution association: %w", err) }
	return nil
}

func (s *Store) removeExecutionAssociation(table, projectID, targetID string) error {
	if err := s.ensureExecutionAssociationTables(); err != nil { return err }
	projectID, targetID = strings.TrimSpace(projectID), strings.TrimSpace(targetID)
	if projectID == "" || targetID == "" { return errors.New("project and execution record IDs are required") }
	project, err := s.Get(projectID)
	if err != nil { return err }
	if project.ArchivedAt != nil { return errors.New("restore the project before changing execution associations") }
	column := executionAssociationColumn(table)
	if column == "" { return errors.New("unsupported execution association") }
	_, err = s.db.Exec(fmt.Sprintf("DELETE FROM %s WHERE project_id=? AND %s=?", table, column), projectID, targetID)
	if err != nil { return fmt.Errorf("remove Project execution association: %w", err) }
	return nil
}

// RemoveAgentTaskReferences removes a deleted task's links from every Project.
func (s *Store) RemoveAgentTaskReferences(taskID string) (int, error) {
	return s.removeExecutionReferences("project_agent_tasks", "task_id", taskID)
}

// RemoveSwarmRunReferences removes a deleted run's links from every Project.
func (s *Store) RemoveSwarmRunReferences(runID string) (int, error) {
	return s.removeExecutionReferences("project_swarm_runs", "run_id", runID)
}

func (s *Store) removeExecutionReferences(table, column, targetID string) (int, error) {
	if err := s.ensureExecutionAssociationTables(); err != nil { return 0, err }
	targetID = strings.TrimSpace(targetID)
	if targetID == "" { return 0, errors.New("execution record ID is required") }
	if (table != "project_agent_tasks" && table != "project_swarm_runs") || (column != "task_id" && column != "run_id") {
		return 0, errors.New("unsupported execution association")
	}
	result, err := s.db.Exec(fmt.Sprintf("DELETE FROM %s WHERE %s=?", table, column), targetID)
	if err != nil { return 0, fmt.Errorf("remove deleted execution record Project links: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return 0, fmt.Errorf("count removed execution record Project links: %w", err) }
	return int(count), nil
}

func executionAssociationColumn(table string) string {
	switch table {
	case "project_agent_tasks":
		return "task_id"
	case "project_swarm_runs":
		return "run_id"
	default:
		return ""
	}
}
