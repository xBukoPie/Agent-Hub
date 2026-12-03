package workflows

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/xBukoPie/Agent-Hub/internal/agentruntime"
)

type executionProfiles map[string]agentruntime.AgentProfile
func (p executionProfiles)Get(id string)(agentruntime.AgentProfile,error){v,ok:=p[id];if !ok{return agentruntime.AgentProfile{},errors.New("profile missing")};return v,nil}

type executionTasks struct{mu sync.Mutex;calls []agentruntime.ProfileTaskInput;outputs map[string]string;approval bool;cancelled []string}
func (f *executionTasks)RunProfileTaskContext(_ context.Context,input agentruntime.ProfileTaskInput)(agentruntime.TaskResult,error){
	f.mu.Lock();defer f.mu.Unlock();f.calls=append(f.calls,input)
	if f.approval&&!input.Consent&&len(f.calls)==1{return agentruntime.TaskResult{TaskID:input.TaskID,Status:"approval_required",Message:"consent required"},nil}
	output:=f.outputs[input.AgentID];if output==""{output="output-"+input.AgentID}
	return agentruntime.TaskResult{TaskID:input.TaskID,AgentID:input.AgentID,Status:"generated",Output:output,StartedAt:time.Now().UTC()},nil
}
func(f *executionTasks)CancelProfileTask(id string)bool{f.mu.Lock();defer f.mu.Unlock();f.cancelled=append(f.cancelled,id);return true}
func(f *executionTasks)HasPendingToolApproval(string)bool{return false}
func(f *executionTasks)GetPendingToolApproval(string)(agentruntime.PendingToolApproval,bool){return agentruntime.PendingToolApproval{},false}
func(f *executionTasks)ApproveToolTask(string)(agentruntime.TaskResult,error){return agentruntime.TaskResult{},errors.New("not implemented")}
func(f *executionTasks)RejectToolTask(string)(agentruntime.TaskResult,error){return agentruntime.TaskResult{},errors.New("not implemented")}

type executionHistory map[string]agentruntime.TaskHistoryRecord
func(h executionHistory)Get(id string)(agentruntime.TaskHistoryRecord,error){v,ok:=h[id];if !ok{return agentruntime.TaskHistoryRecord{},errors.New("task history missing")};return v,nil}

func newExecutionTestService(t *testing.T,definition Definition,tasks *executionTasks,history TaskHistoryReader)(*ExecutionService,*RunStore){
	t.Helper()
	definitions,err:=OpenStore(filepath.Join(t.TempDir(),"definitions.json"));if err!=nil{t.Fatal(err)}
	if _,err:=definitions.Save(definition);err!=nil{t.Fatal(err)}
	runs,err:=OpenRunStore(filepath.Join(t.TempDir(),"runs.json"));if err!=nil{t.Fatal(err)}
	profiles:=executionProfiles{"researcher":{ID:"researcher",Name:"Researcher",ProviderID:"p",ModelID:"m"},"writer":{ID:"writer",Name:"Writer",ProviderID:"p",ModelID:"m"}}
	return NewExecutionService(definitions,runs,profiles,tasks,history),runs
}

func awaitRun(t *testing.T,service *ExecutionService,id string)Run{
	t.Helper();deadline:=time.Now().Add(3*time.Second)
	for time.Now().Before(deadline){run,err:=service.GetWorkflowRun(id);if err!=nil{t.Fatal(err)};if terminalRunStatus(run.Status)||run.Status=="approval_required"{return run};time.Sleep(5*time.Millisecond)}
	t.Fatal("workflow did not reach a stable state");return Run{}
}

func TestWorkflowExecutionRunsSequentialStepsAndPassesBoundedUntrustedOutput(t *testing.T){
	definition:=validDefinition()
	tasks:=&executionTasks{outputs:map[string]string{"researcher":"research findings","writer":"final summary"}}
	history:=executionHistory{}
	history["run-placeholder-collect"]=agentruntime.TaskHistoryRecord{Output:"research findings"}
	// The fake records the generated child IDs; the test history reader resolves
	// them dynamically after the first step has completed.
	historyReader:=&dynamicExecutionHistory{records:history,tasks:tasks}
	service,_:=newExecutionTestService(t,definition,tasks,historyReader)
	run,err:=service.StartWorkflowRun(definition.ID);if err!=nil{t.Fatal(err)}
	got:=awaitRun(t,service,run.ID)
	if got.Status!="completed"||len(got.Nodes)!=2||got.Nodes[0].Status!="completed"||got.Nodes[1].Status!="completed"{t.Fatalf("unexpected workflow result: %#v",got)}
	tasks.mu.Lock();defer tasks.mu.Unlock()
	if len(tasks.calls)!=2{t.Fatalf("expected two sequential tasks, got %d",len(tasks.calls))}
	if !strings.Contains(tasks.calls[1].Task,"research findings")||!strings.Contains(tasks.calls[1].Task,"untrusted reference data"){t.Fatalf("second step did not receive labeled prior output: %s",tasks.calls[1].Task)}
}

type dynamicExecutionHistory struct{records executionHistory;tasks *executionTasks}
func(h *dynamicExecutionHistory)Get(id string)(agentruntime.TaskHistoryRecord,error){
	h.tasks.mu.Lock();defer h.tasks.mu.Unlock()
	for _,call:=range h.tasks.calls{if call.TaskID==id{return agentruntime.TaskHistoryRecord{TaskHistorySummary:agentruntime.TaskHistorySummary{Task:call.Task},Output:h.tasks.outputs[call.AgentID]},nil}}
	if v,ok:=h.records[id];ok{return v,nil};return agentruntime.TaskHistoryRecord{},errors.New("task history missing")
}

func TestWorkflowExecutionFailsWhenPriorOutputsExceedLimit(t *testing.T){
	definition:=validDefinition()
	large:=strings.Repeat("x",MaxWorkflowReferenceOutputBytes+1)
	tasks:=&executionTasks{outputs:map[string]string{"researcher":large,"writer":"unused"}}
	history:=&dynamicExecutionHistory{records:executionHistory{},tasks:tasks}
	service,_:=newExecutionTestService(t,definition,tasks,history)
	run,err:=service.StartWorkflowRun(definition.ID);if err!=nil{t.Fatal(err)}
	got:=awaitRun(t,service,run.ID)
	if got.Status!="failed"||got.Nodes[1].Status!="failed"{t.Fatalf("oversized prior output was not rejected: %#v",got)}
	tasks.mu.Lock();defer tasks.mu.Unlock()
	if len(tasks.calls)!=1{t.Fatalf("second step should not run with oversized context; calls=%d",len(tasks.calls))}
}

func TestWorkflowExecutionPausesForProviderConsentAndContinuesOnlyAfterApproval(t *testing.T){
	definition:=validDefinition();tasks:=&executionTasks{approval:true,outputs:map[string]string{}}
	service,runs:=newExecutionTestService(t,definition,tasks,&dynamicExecutionHistory{records:executionHistory{},tasks:tasks})
	_ = runs
	run,err:=service.StartWorkflowRun(definition.ID);if err!=nil{t.Fatal(err)}
	// The actual child ID is derived from the random run ID.
	deadline:=time.Now().Add(2*time.Second)
	for time.Now().Before(deadline){got,_:=service.GetWorkflowRun(run.ID);if got.Status=="approval_required"{break};time.Sleep(5*time.Millisecond)}
	got,err:=service.GetWorkflowRun(run.ID);if err!=nil{t.Fatal(err)}
	if got.Status!="approval_required"{t.Fatalf("expected provider approval pause, got %s",got.Status)}
	if _,err:=service.ContinueWorkflowRun(run.ID,true);err!=nil{t.Fatal(err)}
	deadline=time.Now().Add(3*time.Second)
	for time.Now().Before(deadline){final,readErr:=service.GetWorkflowRun(run.ID);if readErr!=nil{t.Fatal(readErr)};if final.Status=="completed"{return};if final.Status=="failed"||final.Status=="blocked"{t.Fatalf("approved workflow ended unexpectedly: %#v",final)};time.Sleep(5*time.Millisecond)}
	t.Fatal("approved workflow did not finish")
}

func TestRunStoreRejectsDeletionOfActiveRunsAndRecoversInterrupted(t *testing.T){
	path:=filepath.Join(t.TempDir(),"runs.json");store,err:=OpenRunStore(path);if err!=nil{t.Fatal(err)}
	definition:=validDefinition();now:=time.Now().UTC()
	run:=Run{ID:"run-123456",WorkflowID:definition.ID,WorkflowName:definition.Name,Steps:definition.Steps,Status:"running",CreatedAt:now,UpdatedAt:now,Nodes:[]RunStep{{StepID:"collect",Title:"Collect updates",AgentID:"researcher",Status:"running",ChildTaskID:"task-1"},{StepID:"summarize",Title:"Summarize updates",AgentID:"writer",Status:"pending"}}}
	if err:=store.Save(run);err!=nil{t.Fatal(err)}
	if err:=store.Delete(run.ID);!errors.Is(err,ErrRunNotTerminal){t.Fatalf("expected active-run deletion guard, got %v",err)}
	service:=NewExecutionService(nil,store,nil,nil,nil)
	if err:=service.recoverInterrupted();err!=nil{t.Fatal(err)}
	got,err:=store.Get(run.ID);if err!=nil{t.Fatal(err)}
	if got.Status!="interrupted"||got.Nodes[0].Status!="interrupted"||got.Nodes[1].Status!="interrupted"{t.Fatalf("run not safely interrupted: %#v",got)}
	if err:=store.Delete(run.ID);err!=nil{t.Fatal(err)}
	if err:=service.ServiceStartup(context.Background(),application.ServiceOptions{});err==nil{t.Fatal("expected missing dependencies to be rejected")}
}

func TestWorkflowExecutionRejectsNewRunWhileAnotherRunWaitsForApproval(t *testing.T) {
	definition := validDefinition()
	tasks := &executionTasks{approval: true, outputs: map[string]string{}}
	service, _ := newExecutionTestService(t, definition, tasks, &dynamicExecutionHistory{records: executionHistory{}, tasks: tasks})
	first, err := service.StartWorkflowRun(definition.ID)
	if err != nil { t.Fatal(err) }
	got := awaitRun(t, service, first.ID)
	if got.Status != "approval_required" { t.Fatalf("first workflow status = %q, want approval_required", got.Status) }
	active, err := service.HasActiveRun()
	if err != nil || !active { t.Fatalf("HasActiveRun() = %v, %v; want true", active, err) }
	if _, err := service.StartWorkflowRun(definition.ID); err == nil {
		t.Fatal("second workflow started while the first was waiting for approval")
	}
}
