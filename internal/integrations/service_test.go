package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"sync"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeSession struct {
	closed bool
	wait chan struct{}
	info *mcp.InitializeResult
	tools []*mcp.Tool
	resources []*mcp.Resource
	prompts []*mcp.Prompt
	calls int
	blockCalls bool
	callStarted chan struct{}
	resourceResult *mcp.ReadResourceResult
	promptResult *mcp.GetPromptResult
	callMu sync.Mutex
}

func (f *fakeSession) Close() error { if !f.closed { f.closed=true; close(f.wait) }; return nil }
func (f *fakeSession) Wait() error { <-f.wait; return nil }
func (f *fakeSession) InitializeResult() *mcp.InitializeResult { return f.info }
func (f *fakeSession) ListTools(context.Context,*mcp.ListToolsParams)(*mcp.ListToolsResult,error){ return &mcp.ListToolsResult{Tools:f.tools},nil }
func (f *fakeSession) ListResources(context.Context,*mcp.ListResourcesParams)(*mcp.ListResourcesResult,error){ return &mcp.ListResourcesResult{Resources:f.resources},nil }
func (f *fakeSession) ListPrompts(context.Context,*mcp.ListPromptsParams)(*mcp.ListPromptsResult,error){ return &mcp.ListPromptsResult{Prompts:f.prompts},nil }
func (f *fakeSession) ReadResource(context.Context,*mcp.ReadResourceParams)(*mcp.ReadResourceResult,error){ return f.resourceResult,nil }
func (f *fakeSession) GetPrompt(context.Context,*mcp.GetPromptParams)(*mcp.GetPromptResult,error){ return f.promptResult,nil }
func (f *fakeSession) CallTool(ctx context.Context,_ *mcp.CallToolParams)(*mcp.CallToolResult,error){
	f.callMu.Lock(); f.calls++; started:=f.callStarted; block:=f.blockCalls; f.callMu.Unlock()
	if started!=nil { select { case <-started: default: close(started) } }
	if block { <-ctx.Done(); return nil,ctx.Err() }
	return &mcp.CallToolResult{StructuredContent:map[string]any{"ok":true}},nil
}

type fakeConnector struct { value session; err error }
func (f fakeConnector) Connect(context.Context,MCPServerConfig)(session,error){ return f.value,f.err }

func testConfig() MCPServerConfig {
	return MCPServerConfig{Name:"Test server",Command:"node",Args:[]string{"server.js"},Enabled:true}
}

func TestStorePersistsValidatedDefinitionsWithoutLaunching(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"integrations.json")
	store,err:=OpenStore(path); if err!=nil { t.Fatal(err) }
	item,err:=store.Save(MCPServerConfig{Name:"Test",Command:"node",Args:[]string{"server.js"},Enabled:true}); if err!=nil { t.Fatal(err) }
	if item.ID=="" { t.Fatal("expected generated stable ID") }
	data,err:=os.ReadFile(path); if err!=nil { t.Fatal(err) }
	if strings.Contains(string(data),"env") { t.Fatal("store should not include arbitrary environment variables") }
	reopened,err:=OpenStore(path); if err!=nil { t.Fatal(err) }
	got,ok:=reopened.Get(item.ID); if !ok || got.Command!="node" || len(got.Args)!=1 || got.Args[0]!="server.js" { t.Fatalf("unexpected persisted config: %#v",got) }
}

func TestConfigRejectsInvalidArgumentsAndWorkingDirectory(t *testing.T) {
	item:=testConfig(); item.ID="0123456789abcdef0123456789abcdef"; item.Args=[]string{"ok\x00bad"}
	if err:=item.Validate(); err==nil { t.Fatal("NUL argument must be rejected") }
	item=testConfig(); item.ID="0123456789abcdef0123456789abcdef"; item.WorkingDirectory="relative/path"
	if err:=item.Validate(); err==nil { t.Fatal("relative working directory must be rejected") }
	item=testConfig(); item.ID="0123456789abcdef0123456789abcdef"; item.Args=make([]string,maxArgumentCount+1)
	if err:=item.Validate(); err==nil { t.Fatal("too many arguments must be rejected") }
}

func TestConnectDiscoversMetadataButDoesNotCallRemoteTools(t *testing.T) {
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	config,err:=store.Save(testConfig()); if err!=nil { t.Fatal(err) }
	tool:=&mcp.Tool{Name:"read_status",Title:"Read status",Description:"Read only metadata.",InputSchema:map[string]any{"type":"object","properties":map[string]any{}}}
	fake:=&fakeSession{wait:make(chan struct{}),info:&mcp.InitializeResult{ProtocolVersion:"2026-07-28",ServerInfo:&mcp.Implementation{Name:"test-server",Version:"1.0"},Capabilities:&mcp.ServerCapabilities{Tools:&mcp.ToolCapabilities{}}},tools:[]*mcp.Tool{tool}}
	service:=NewService(store); service.connector=fakeConnector{value:fake}
	view,err:=service.ConnectMCPServer(config.ID); if err!=nil { t.Fatal(err) }
	if view.Status!="connected" || view.ServerName!="test-server" || len(view.Tools)!=1 { t.Fatalf("unexpected connection view: %#v",view) }
	if !strings.HasPrefix(view.Tools[0].ID,"mcp."+config.ID+".") { t.Fatalf("tool ID is not namespaced: %q",view.Tools[0].ID) }
	if err:=service.DisconnectMCPServer(config.ID); err!=nil { t.Fatal(err) }
	if fake.closed!=true { t.Fatal("disconnect did not close the session") }
}

func TestConnectFailureIsReportedAndDoesNotCreateSession(t *testing.T) {
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	config,err:=store.Save(testConfig()); if err!=nil { t.Fatal(err) }
	service:=NewService(store); service.connector=fakeConnector{err:errors.New("failed to start process")}
	view,err:=service.ConnectMCPServer(config.ID)
	if err==nil || view.Status!="error" || view.LastError=="" { t.Fatalf("expected visible connection error, got view=%#v err=%v",view,err) }
}

func TestConnectRejectsDisabledServer(t *testing.T) {
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	item:=testConfig(); item.Enabled=false
	config,err:=store.Save(item); if err!=nil { t.Fatal(err) }
	service:=NewService(store); service.connector=fakeConnector{err:errors.New("should not be called")}
	if _,err:=service.ConnectMCPServer(config.ID); err==nil { t.Fatal("disabled server should not connect") }
}

func TestServiceShutdownClosesAllSessions(t *testing.T) {
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	config,err:=store.Save(testConfig()); if err!=nil { t.Fatal(err) }
	fake:=&fakeSession{wait:make(chan struct{}),info:&mcp.InitializeResult{ProtocolVersion:"2026-07-28",Capabilities:&mcp.ServerCapabilities{Tools:&mcp.ToolCapabilities{}}}}
	service:=NewService(store); service.connector=fakeConnector{value:fake}
	if _,err:=service.ConnectMCPServer(config.ID); err!=nil { t.Fatal(err) }
	if err:=service.ServiceShutdown(); err!=nil { t.Fatal(err) }
	if !fake.closed { t.Fatal("shutdown did not close MCP session") }
}

func TestProcessConnectorReportsMissingExecutable(t *testing.T) {
	config:=testConfig()
	config.Command=filepath.Join(t.TempDir(),"missing-executable")
	_,err:=(processConnector{}).Connect(context.Background(),config)
	if err==nil { t.Fatal("missing executable should fail") }
}

func TestDiscoverySkipsInvalidSchemas(t *testing.T) {
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	config,err:=store.Save(testConfig()); if err!=nil { t.Fatal(err) }
	fake:=&fakeSession{wait:make(chan struct{}),info:&mcp.InitializeResult{ProtocolVersion:"2026-07-28",Capabilities:&mcp.ServerCapabilities{Tools:&mcp.ToolCapabilities{}}},tools:[]*mcp.Tool{
		{Name:"valid",InputSchema:map[string]any{"type":"object"}},
		{Name:"invalid",InputSchema:map[string]any{"type":"array"}},
	}}
	service:=NewService(store); service.connector=fakeConnector{value:fake}
	view,err:=service.ConnectMCPServer(config.ID); if err!=nil { t.Fatal(err) }
	if len(view.Tools)!=1 || view.Tools[0].Name!="valid" { t.Fatalf("unexpected tool metadata: %#v",view.Tools) }
	_ = service.ServiceShutdown()
}

func newIntegrationToolAuthorization(t *testing.T) *toolregistry.Service {
	t.Helper()
	dir:=t.TempDir()
	permissions,err:=toolregistry.OpenPermissionStore(filepath.Join(dir,"permissions.json")); if err!=nil { t.Fatal(err) }
	audit,err:=toolregistry.OpenAuditStore(filepath.Join(dir,"audit.jsonl")); if err!=nil { t.Fatal(err) }
	service:=toolregistry.NewService(toolregistry.NewRegistry(),permissions,usageledger.New(),audit,executionpolicy.Default)
	t.Cleanup(func(){ _=service.ServiceShutdown() })
	return service
}

func waitIntegrationToolResult(t *testing.T, events <-chan toolregistry.ToolExecutionResult, executionID string) toolregistry.ToolExecutionResult {
	t.Helper()
	timer:=time.NewTimer(4*time.Second); defer timer.Stop()
	for { select {
	case result:=<-events: if result.ExecutionID==executionID && result.Status=="cancelled" { return result }
	case <-timer.C: t.Fatal("timed out waiting for MCP tool execution"); return toolregistry.ToolExecutionResult{}
	} }
}

func TestMCPToolBridgeRequiresAgentGrantAndApprovalAndCancelsOnDisconnect(t *testing.T) {
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	config,err:=store.Save(testConfig()); if err!=nil { t.Fatal(err) }
	fake:=&fakeSession{
		wait:make(chan struct{}), callStarted:make(chan struct{}), blockCalls:true,
		info:&mcp.InitializeResult{ProtocolVersion:"2026-07-28",ServerInfo:&mcp.Implementation{Name:"test-server",Version:"1.0"},Capabilities:&mcp.ServerCapabilities{Tools:&mcp.ToolCapabilities{}}},
		tools:[]*mcp.Tool{{Name:"update_record",Description:"Update a record.",InputSchema:map[string]any{
			"type":"object","properties":map[string]any{"text":map[string]any{"type":"string"}},
			"required":[]any{"text"},"additionalProperties":false,
		}}},
	}
	authorization:=newIntegrationToolAuthorization(t)
	events:=make(chan toolregistry.ToolExecutionResult,8)
	authorization.SetEventEmitter(func(_ string,data any){ if result,ok:=data.(toolregistry.ToolExecutionResult); ok { events<-result } })
	service:=NewService(store); service.connector=fakeConnector{value:fake}; service.SetToolAuthorizationService(authorization)
	view,err:=service.ConnectMCPServer(config.ID); if err!=nil { t.Fatal(err) }
	if len(view.Tools)!=1 || !view.Tools[0].Registered { t.Fatalf("remote tool was not registered: %#v",view.Tools) }
	toolID:=view.Tools[0].ID
	input:=`{"text":"hello"}`
	denied,err:=authorization.StartToolCall("agent-a",toolID,input,""); if err!=nil { t.Fatal(err) }
	if denied.Status!="blocked" { t.Fatalf("remote tool should start denied: %#v",denied) }
	if err:=authorization.SetAgentToolPermission("agent-a",toolID,true); err!=nil { t.Fatal(err) }
	pending,err:=authorization.StartToolCall("agent-a",toolID,input,""); if err!=nil { t.Fatal(err) }
	if pending.Status!="approval_required" || pending.ApprovalToken=="" { t.Fatalf("external MCP tool should require approval: %#v",pending) }
	started,err:=authorization.StartToolCall("agent-a",toolID,input,pending.ApprovalToken); if err!=nil { t.Fatal(err) }
	if started.Status!="running" { t.Fatalf("approved MCP tool did not start: %#v",started) }
	select { case <-fake.callStarted: case <-time.After(2*time.Second): t.Fatal("remote MCP handler did not start") }
	if err:=service.DisconnectMCPServer(config.ID); err!=nil { t.Fatal(err) }
	completed:=waitIntegrationToolResult(t,events,started.ExecutionID)
	if completed.ExecutionID!=started.ExecutionID || completed.Status!="cancelled" { t.Fatalf("disconnect did not cancel remote tool call: %#v",completed) }
	for _,definition:=range authorization.ListTools() { if definition.ID==toolID { t.Fatal("disconnect left a stale remote tool registered") } }
	fake.callMu.Lock(); calls:=fake.calls; fake.callMu.Unlock()
	if calls!=1 { t.Fatalf("expected one remote tool call, got %d",calls) }
	_ = service.ServiceShutdown()
}

func TestCompileJSONSchemaValidatorEnforcesRemoteSchema(t *testing.T) {
	validator,err:=compileJSONSchemaValidator(json.RawMessage(`{"type":"object","properties":{"count":{"type":"integer","minimum":1}},"required":["count"],"additionalProperties":false}`))
	if err!=nil { t.Fatal(err) }
	if err:=validator(json.RawMessage(`{"count":2}`)); err!=nil { t.Fatalf("valid schema input rejected: %v",err) }
	for _,input:=range []string{`{}`,`{"count":"two"}`,`{"count":0}`,`{"count":2,"extra":true}`,`{"count":2} {"count":3}`} {
		if err:=validator(json.RawMessage(input)); err==nil { t.Fatalf("invalid schema input accepted: %s",input) }
	}
}

func TestCompileJSONSchemaValidatorRejectsExternalReferences(t *testing.T) {
	_,err:=compileJSONSchemaValidator(json.RawMessage(`{"type":"object","$ref":"https://example.invalid/schema.json"}`))
	if err==nil { t.Fatal("external JSON Schema references must not be fetched or accepted") }
}

func TestResourceAndPromptPreviewsRequireExplicitSelection(t *testing.T) {
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	config,err:=store.Save(testConfig()); if err!=nil { t.Fatal(err) }
	fake:=&fakeSession{
		wait:make(chan struct{}),
		info:&mcp.InitializeResult{ProtocolVersion:"2026-07-28",Capabilities:&mcp.ServerCapabilities{Resources:&mcp.ResourceCapabilities{},Prompts:&mcp.PromptCapabilities{}}},
		resources:[]*mcp.Resource{{URI:"notes://readme",Name:"Readme",MIMEType:"text/plain"}},
		prompts:[]*mcp.Prompt{{Name:"summarize",Description:"A sample prompt.",Arguments:[]*mcp.PromptArgument{{Name:"topic",Required:true}}}},
		resourceResult:&mcp.ReadResourceResult{Contents:[]*mcp.ResourceContents{{URI:"notes://readme",MIMEType:"text/plain",Text:"External note content."}}},
		promptResult:&mcp.GetPromptResult{Description:"Preview only",Messages:[]*mcp.PromptMessage{{Role:"user",Content:&mcp.TextContent{Text:"Summarize the selected topic."}}}},
	}
	service:=NewService(store); service.connector=fakeConnector{value:fake}
	if _,err:=service.ConnectMCPServer(config.ID); err!=nil { t.Fatal(err) }
	resource,err:=service.ReadMCPResource(config.ID,"notes://readme")
	if err!=nil || resource.Text!="External note content." || !strings.Contains(resource.TrustNotice,"Untrusted") { t.Fatalf("unexpected resource preview: %#v err=%v",resource,err) }
	if _,err:=service.ReadMCPResource(config.ID,"notes://not-advertised"); err==nil { t.Fatal("unadvertised resource URI must be rejected") }
	if _,err:=service.GetMCPServerPrompt(config.ID,"summarize",nil); err==nil { t.Fatal("required prompt argument must be enforced") }
	prompt,err:=service.GetMCPServerPrompt(config.ID,"summarize",map[string]string{"topic":"project notes"})
	if err!=nil || prompt.Name!="summarize" || !strings.Contains(prompt.TrustNotice,"not been inserted") { t.Fatalf("unexpected prompt preview: %#v err=%v",prompt,err) }
	if _,err:=service.GetMCPServerPrompt(config.ID,"summarize",map[string]string{"unknown":"value"}); err==nil { t.Fatal("unknown prompt arguments must be rejected") }
	if err:=service.DisconnectMCPServer(config.ID); err!=nil { t.Fatal(err) }
}

func TestMCPServerHelperProcess(t *testing.T) {
	if flag.Lookup("test.run")==nil || flag.Lookup("test.run").Value.String()!="^TestMCPServerHelperProcess$" { return }
	version:="safe"
	if os.Getenv("AGENTHUB_SHOULD_NOT_LEAK")!="" { version="leaked" }
	server:=mcp.NewServer(&mcp.Implementation{Name:"agent-hub-stdio-test",Version:version},&mcp.ServerOptions{HasTools:true})
	mcp.AddTool(server,&mcp.Tool{Name:"status"},func(context.Context,*mcp.CallToolRequest,struct{})(*mcp.CallToolResult,any,error){
		return &mcp.CallToolResult{Content:[]mcp.Content{&mcp.TextContent{Text:"ready"}}},nil,nil
	})
	_ = server.Run(context.Background(),&mcp.StdioTransport{})
	os.Exit(0)
}

func TestProcessConnectorNegotiatesWithRealStdioServer(t *testing.T) {
	t.Setenv("AGENTHUB_SHOULD_NOT_LEAK","private-marker")
	executable,err:=os.Executable(); if err!=nil { t.Fatal(err) }
	store,err:=OpenStore(filepath.Join(t.TempDir(),"integrations.json")); if err!=nil { t.Fatal(err) }
	config:=testConfig()
	config.Command=executable
	config.Args=[]string{"-test.run=^TestMCPServerHelperProcess$"}
	saved,err:=store.Save(config); if err!=nil { t.Fatal(err) }
	service:=NewService(store)
	view,err:=service.ConnectMCPServer(saved.ID)
	if err!=nil { t.Fatalf("stdio MCP handshake failed: %v",err) }
	if view.Status!="connected" || view.ServerVersion!="safe" || len(view.Tools)!=1 || view.Tools[0].Name!="status" { t.Fatalf("unexpected stdio MCP connection: %#v",view) }
	if err:=service.ServiceShutdown(); err!=nil { t.Fatalf("stdio MCP shutdown failed: %v",err) }
}
