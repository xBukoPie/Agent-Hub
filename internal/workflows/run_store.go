package workflows

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	runStoreSchemaVersion = 1
	maxRunStoreBytes = 16 << 20
	MaxStoredRuns = 100
)

var (
	ErrRunNotFound = errors.New("workflow run not found")
	ErrRunNotTerminal = errors.New("only terminal workflow runs can be deleted")
)

type RunStep struct {
	StepID string `json:"stepId"`
	Title string `json:"title"`
	AgentID string `json:"agentId"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	Auto bool `json:"auto,omitempty"`
	Status string `json:"status"`
	ChildTaskID string `json:"childTaskId,omitempty"`
	Message string `json:"message,omitempty"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// Run contains a workflow-definition snapshot and references to ordinary
// Agent Task history. Outputs remain in the existing task-history database.
type Run struct {
	ID string `json:"id"`
	WorkflowID string `json:"workflowId"`
	WorkflowName string `json:"workflowName"`
	Steps []Step `json:"definitionSteps"`
	Nodes []RunStep `json:"steps"`
	Status string `json:"status"`
	Message string `json:"message,omitempty"`
	CurrentStepID string `json:"currentStepId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type runDocument struct {
	SchemaVersion int `json:"schemaVersion"`
	Runs []Run `json:"runs"`
}

type RunStore struct {
	path string
	mu sync.Mutex
}

func OpenRunStore(path string) (*RunStore, error) {
	if strings.TrimSpace(path) == "" { return nil, errors.New("workflow run storage path is required") }
	store := &RunStore{path:path}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, err := store.loadLocked(); err != nil { return nil, err }
	return store, nil
}

func (s *RunStore) Save(run Run) error {
	if s == nil || strings.TrimSpace(s.path)=="" { return errors.New("workflow run store is unavailable") }
	if err := validateRun(run); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return err }
	found := false
	for i := range doc.Runs {
		if doc.Runs[i].ID == run.ID { doc.Runs[i] = cloneRun(run); found=true; break }
	}
	if !found {
		if len(doc.Runs)>=MaxStoredRuns { return fmt.Errorf("workflow run history reached its %d-run limit; delete older terminal runs",MaxStoredRuns) }
		doc.Runs=append(doc.Runs,cloneRun(run))
	}
	return s.persistLocked(doc)
}

func (s *RunStore) Get(id string) (Run,error) {
	if s==nil || strings.TrimSpace(s.path)=="" { return Run{},errors.New("workflow run store is unavailable") }
	s.mu.Lock(); defer s.mu.Unlock()
	doc,err:=s.loadLocked(); if err!=nil{return Run{},err}
	for _,run:=range doc.Runs { if run.ID==strings.TrimSpace(id) { return cloneRun(run),nil } }
	return Run{},ErrRunNotFound
}

func (s *RunStore) List(limit int) ([]Run,error) {
	if s==nil || strings.TrimSpace(s.path)=="" { return nil,errors.New("workflow run store is unavailable") }
	if limit<=0 || limit>MaxStoredRuns { limit=MaxStoredRuns }
	s.mu.Lock(); defer s.mu.Unlock()
	doc,err:=s.loadLocked(); if err!=nil{return nil,err}
	items:=make([]Run,len(doc.Runs)); for i,run:=range doc.Runs { items[i]=cloneRun(run) }
	sort.Slice(items,func(i,j int)bool{return items[i].CreatedAt.After(items[j].CreatedAt)})
	if len(items)>limit { items=items[:limit] }
	return items,nil
}

func (s *RunStore) Delete(id string) error {
	if s==nil || strings.TrimSpace(s.path)=="" { return errors.New("workflow run store is unavailable") }
	s.mu.Lock(); defer s.mu.Unlock()
	doc,err:=s.loadLocked(); if err!=nil{return err}
	for i,run:=range doc.Runs {
		if run.ID!=strings.TrimSpace(id) {continue}
		if !terminalRunStatus(run.Status) {return ErrRunNotTerminal}
		doc.Runs=append(doc.Runs[:i],doc.Runs[i+1:]...)
		return s.persistLocked(doc)
	}
	return ErrRunNotFound
}

func (s *RunStore) loadLocked() (runDocument,error) {
	doc:=runDocument{SchemaVersion:runStoreSchemaVersion,Runs:[]Run{}}
	file,err:=os.Open(s.path)
	if err!=nil {if errors.Is(err,os.ErrNotExist){return doc,nil};return runDocument{},fmt.Errorf("open workflow runs: %w",err)}
	defer file.Close()
	data,err:=io.ReadAll(io.LimitReader(file,maxRunStoreBytes+1)); if err!=nil{return runDocument{},err}
	if len(data)>maxRunStoreBytes{return runDocument{},errors.New("workflow run store exceeds 16 MiB")}
	decoder:=json.NewDecoder(bytes.NewReader(data)); decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&doc);err!=nil{return runDocument{},fmt.Errorf("decode workflow runs: %w",err)}
	var trailing any
	if err:=decoder.Decode(&trailing);err!=io.EOF {if err==nil{return runDocument{},errors.New("workflow run store contains multiple JSON values")};return runDocument{},err}
	if doc.SchemaVersion!=runStoreSchemaVersion{return runDocument{},fmt.Errorf("unsupported workflow run schema version %d",doc.SchemaVersion)}
	if doc.Runs==nil {doc.Runs=[]Run{}}
	if len(doc.Runs)>MaxStoredRuns{return runDocument{},errors.New("workflow run store contains too many runs")}
	seen:=map[string]struct{}{}
	for _,run:=range doc.Runs {if err:=validateRun(run);err!=nil{return runDocument{},err};if _,ok:=seen[run.ID];ok{return runDocument{},fmt.Errorf("duplicate workflow run ID %q",run.ID)};seen[run.ID]=struct{}{}}
	return doc,nil
}

func (s *RunStore) persistLocked(doc runDocument) error {
	data,err:=json.MarshalIndent(doc,"","  ");if err!=nil{return err};data=append(data,'\n')
	if len(data)>maxRunStoreBytes{return errors.New("workflow run store would exceed 16 MiB")}
	dir:=filepath.Dir(s.path);if err:=os.MkdirAll(dir,0o700);err!=nil{return err}
	temp,err:=os.CreateTemp(dir,".workflow-runs-*.tmp");if err!=nil{return err}
	name:=temp.Name();defer os.Remove(name)
	if err:=temp.Chmod(0o600);err!=nil{_ = temp.Close();return err}
	if _,err:=temp.Write(data);err!=nil{_ = temp.Close();return err}
	if err:=temp.Sync();err!=nil{_ = temp.Close();return err}
	if err:=temp.Close();err!=nil{return err}
	if err:=os.Rename(name,s.path);err!=nil{return fmt.Errorf("replace workflow run history: %w",err)}
	return nil
}

func validateRun(run Run) error {
	if !validID(run.ID) || !validID(run.WorkflowID) || strings.TrimSpace(run.WorkflowName)=="" || len(run.Steps)==0 || len(run.Steps)>MaxSteps || len(run.Nodes)!=len(run.Steps) {
		return errors.New("invalid workflow run record")
	}
	switch run.Status {case "queued","running","approval_required","completed","failed","blocked","cancelled","interrupted":default:return fmt.Errorf("invalid workflow run status %q",run.Status)}
	for i,node:=range run.Nodes {
		step:=run.Steps[i]
		if node.StepID!=step.ID || node.AgentID!=step.AgentID || node.Title!=step.Title {return errors.New("workflow run step snapshot mismatch")}
		switch node.Status {case "pending","running","approval_required","completed","failed","blocked","cancelled","interrupted":default:return fmt.Errorf("invalid workflow step status %q",node.Status)}
		if node.ChildTaskID!="" && len(node.ChildTaskID)>128 {return errors.New("workflow child task ID is too long")}
	}
	return nil
}

func cloneRun(run Run) Run {
	run.Steps=append([]Step(nil),run.Steps...)
	run.Nodes=append([]RunStep(nil),run.Nodes...)
	for i:=range run.Nodes {if run.Nodes[i].FinishedAt!=nil {value:=*run.Nodes[i].FinishedAt;run.Nodes[i].FinishedAt=&value}}
	if run.FinishedAt!=nil {value:=*run.FinishedAt;run.FinishedAt=&value}
	return run
}

func terminalRunStatus(status string) bool {
	switch status {case "completed","failed","blocked","cancelled","interrupted":return true;default:return false}
}

func setRunFinished(run *Run,status,message string,at time.Time) {
	run.Status=status;run.Message=message;run.FinishedAt=&at;run.UpdatedAt=at
}
