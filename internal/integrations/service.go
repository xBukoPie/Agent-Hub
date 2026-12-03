package integrations

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
)

const (
	connectTimeout = 20 * time.Second
	discoveryTimeout = 12 * time.Second
	maxStderrBytes = 4096
	maxToolsPerServer = 500
	maxResourcesPerServer = 500
	maxPromptsPerServer = 500
)

type session interface {
	Close() error
	Wait() error
	InitializeResult() *mcp.InitializeResult
	ListTools(context.Context, *mcp.ListToolsParams) (*mcp.ListToolsResult, error)
	ListResources(context.Context, *mcp.ListResourcesParams) (*mcp.ListResourcesResult, error)
	ListPrompts(context.Context, *mcp.ListPromptsParams) (*mcp.ListPromptsResult, error)
	ReadResource(context.Context, *mcp.ReadResourceParams) (*mcp.ReadResourceResult, error)
	GetPrompt(context.Context, *mcp.GetPromptParams) (*mcp.GetPromptResult, error)
	CallTool(context.Context, *mcp.CallToolParams) (*mcp.CallToolResult, error)
}

type connector interface {
	Connect(context.Context, MCPServerConfig) (session, error)
}

type processConnector struct{}

func (processConnector) Connect(ctx context.Context, config MCPServerConfig) (session, error) {
	if config.WorkingDirectory != "" {
		info, err := os.Stat(config.WorkingDirectory)
		if err != nil { return nil, fmt.Errorf("working directory is unavailable: %w", err) }
		if !info.IsDir() { return nil, errors.New("working directory is not a directory") }
	}
	cmd := exec.Command(config.Command, config.Args...)
	cmd.Env = safeProcessEnvironment()
	if config.WorkingDirectory != "" { cmd.Dir = filepath.Clean(config.WorkingDirectory) }
	cmd.Stderr = &boundedBuffer{}
	transport := &mcp.CommandTransport{Command:cmd, TerminateDuration:3*time.Second}
	client := mcp.NewClient(&mcp.Implementation{Name:"Agent Hub", Version:"0.1.0"}, &mcp.ClientOptions{
		Capabilities:&mcp.ClientCapabilities{},
	})
	// The SDK connection context also owns the session lifetime. Keep it alive
	// after a successful handshake; cancel it only when the connection times out.
	sessionCtx, cancel := context.WithCancel(context.Background())
	type connectResult struct { value *mcp.ClientSession; err error }
	done := make(chan connectResult,1)
	go func(){ value,err:=client.Connect(sessionCtx,transport,nil); done<-connectResult{value:value,err:err} }()
	timer := time.NewTimer(connectTimeout)
	defer timer.Stop()
	select {
	case result := <-done:
		if result.err != nil { cancel(); return nil, result.err }
		return &managedSession{ClientSession:result.value,cancel:cancel},nil
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	case <-timer.C:
		cancel()
		return nil, context.DeadlineExceeded
	}
}

type managedSession struct {
	*mcp.ClientSession
	cancel context.CancelFunc
	once sync.Once
}

func (s *managedSession) Close() error {
	if s == nil { return nil }
	var err error
	s.once.Do(func(){ err=s.ClientSession.Close(); s.cancel() })
	return err
}


func safeProcessEnvironment() []string {
	allowed:=map[string]struct{}{
		"PATH":{}, "PATHEXT":{}, "SYSTEMROOT":{}, "WINDIR":{}, "TEMP":{}, "TMP":{},
		"USERPROFILE":{}, "HOMEDRIVE":{}, "HOMEPATH":{}, "APPDATA":{}, "LOCALAPPDATA":{},
		"PROGRAMDATA":{}, "PROGRAMFILES":{}, "PROGRAMFILES(X86)":{}, "PROGRAMW6432":{},
		"HOME":{}, "TMPDIR":{}, "XDG_CONFIG_HOME":{}, "XDG_DATA_HOME":{}, "XDG_CACHE_HOME":{},
		"LANG":{}, "LC_ALL":{}, "LC_CTYPE":{}, "TZ":{},
	}
	env:=make([]string,0,len(allowed))
	for _,entry:=range os.Environ() {
		key,_,ok:=strings.Cut(entry,"=")
		if !ok { continue }
		if _,ok:=allowed[strings.ToUpper(key)]; ok { env=append(env,entry) }
	}
	return env
}

type boundedBuffer struct { mu sync.Mutex; data []byte }
func (b *boundedBuffer) Write(p []byte) (int,error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p)>=maxStderrBytes {
		b.data=append(b.data[:0],p[len(p)-maxStderrBytes:]...)
	} else {
		b.data=append(b.data,p...)
		if len(b.data)>maxStderrBytes { b.data=append([]byte(nil),b.data[len(b.data)-maxStderrBytes:]...) }
	}
	return len(p),nil
}

type runtimeState struct {
	status string
	session session
	serverName string
	serverVersion string
	protocolVersion string
	lastConnectedAt *time.Time
	lastError string
	tools []MCPToolInfo
	resources []MCPResourceInfo
	prompts []MCPPromptInfo
	connecting bool
	connectCancel context.CancelFunc
	registeredTools map[string]struct{}
}

type Service struct {
	store *Store
	connector connector
	toolAuthorization *toolregistry.Service
	mu sync.Mutex
	operationMu sync.Mutex
	runtimes map[string]*runtimeState
	closed bool
	wg sync.WaitGroup
	emit func(string,any)
}

func NewService(store *Store) *Service {
	return &Service{store:store,connector:processConnector{},runtimes:make(map[string]*runtimeState)}
}

func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	if s==nil || s.store==nil { return errors.New("integration store is unavailable") }
	s.mu.Lock(); defer s.mu.Unlock()
	if s.closed { return errors.New("integration service is shut down") }
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s==nil { return nil }
	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return nil }
	s.closed=true
	for _,state:=range s.runtimes { if state.connectCancel!=nil { state.connectCancel() } }
	s.mu.Unlock()

	// Let in-flight connect/refresh/disconnect operations observe cancellation
	// and finish before taking ownership of the remaining sessions.
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	s.mu.Lock()
	var active []session
	var serverIDs []string
	for id,state:=range s.runtimes {
		serverIDs=append(serverIDs,id)
		if state.session!=nil { active=append(active,state.session); state.session=nil; state.status="disconnected" }
	}
	s.mu.Unlock()
	for _,id:=range serverIDs { s.unregisterAllTools(id) }
	var wg sync.WaitGroup
	errs:=make(chan error,len(active))
	for _,item:=range active { wg.Add(1); go func(item session){ defer wg.Done(); if err:=item.Close(); err!=nil { errs<-err } }(item) }
	wg.Wait()
	s.wg.Wait()
	close(errs)
	var combined error
	for err:=range errs { combined=errors.Join(combined,err) }
	return combined
}

func (s *Service) SetToolAuthorizationService(service *toolregistry.Service) { s.mu.Lock(); s.toolAuthorization=service; s.mu.Unlock() }

func (s *Service) SetEventEmitter(emit func(string,any)) { s.mu.Lock(); s.emit=emit; s.mu.Unlock() }

func (s *Service) ListMCPServers() []MCPServerView {
	if s==nil || s.store==nil { return []MCPServerView{} }
	configs:=s.store.List()
	items:=make([]MCPServerView,0,len(configs))
	for _,config:=range configs { items=append(items,s.view(config)) }
	return items
}

func (s *Service) SaveMCPServer(config MCPServerConfig) (MCPServerView,error) {
	if s==nil || s.store==nil { return MCPServerView{},errors.New("integration service is unavailable") }
	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return MCPServerView{},errors.New("integration service is shutting down") }
	if config.ID!="" { if state:=s.runtimes[config.ID]; state!=nil && (state.session!=nil || state.connecting) { s.mu.Unlock(); return MCPServerView{},errors.New("disconnect the MCP server before editing its configuration") } }
	s.mu.Unlock()
	saved,err:=s.store.Save(config)
	if err!=nil { return MCPServerView{},err }
	s.mu.Lock()
	if s.runtimes[saved.ID]==nil { s.runtimes[saved.ID]=&runtimeState{status:"configured"} }
	s.mu.Unlock()
	s.publish(saved.ID)
	return s.view(saved),nil
}

func (s *Service) RemoveMCPServer(id string) error {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	if _,ok:=s.store.Get(id); !ok { return errors.New("MCP server was not found") }
	if err:=s.disconnectMCPServerLocked(id); err!=nil { return fmt.Errorf("could not stop MCP server: %w",err) }
	if err:=s.store.Delete(id); err!=nil { return err }
	s.mu.Lock(); delete(s.runtimes,id); s.mu.Unlock()
	s.publish(id)
	return nil
}

func (s *Service) ConnectMCPServer(id string) (MCPServerView,error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	config,ok:=s.store.Get(id)
	if !ok { return MCPServerView{},errors.New("MCP server was not found") }
	if !config.Enabled { return MCPServerView{},errors.New("enable this MCP server before connecting") }
	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return MCPServerView{},errors.New("integration service is shutting down") }
	state:=s.runtimeLocked(id)
	if state.session!=nil { view:=s.viewLocked(config,state); s.mu.Unlock(); return view,nil }
	if state.connecting { s.mu.Unlock(); return MCPServerView{},errors.New("MCP server is already connecting") }
	connectCtx,connectCancel:=context.WithCancel(context.Background())
	state.connecting=true; state.connectCancel=connectCancel; state.status="connecting"; state.lastError=""
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	defer connectCancel()
	s.publish(id)

	ctx,cancel:=context.WithTimeout(connectCtx,connectTimeout+time.Second)
	defer cancel()
	connected,err:=s.connector.Connect(ctx,config)
	if err!=nil {
		s.mu.Lock(); state=s.runtimeLocked(id); state.connecting=false; state.connectCancel=nil; state.status="error"; state.lastError=safeError(err); s.mu.Unlock()
		s.publish(id)
		return s.view(config),fmt.Errorf("connect MCP server: %s",safeError(err))
	}
	discoveryCtx,discoveryCancel:=context.WithTimeout(connectCtx,discoveryTimeout)
	defer discoveryCancel()
	tools,resources,prompts,err:=discover(discoveryCtx,connected,id)
	if err!=nil {
		_ = connected.Close()
		s.mu.Lock(); state=s.runtimeLocked(id); state.connecting=false; state.connectCancel=nil; state.status="error"; state.lastError="Connected, but capability discovery failed: "+safeError(err); s.mu.Unlock()
		s.publish(id)
		return s.view(config),errors.New("MCP server connected, but capability discovery failed")
	}
	tools=s.syncDynamicTools(id,connected,tools)
	info:=connected.InitializeResult()
	now:=time.Now().UTC()
	s.mu.Lock()
	state=s.runtimeLocked(id)
	if s.closed { state.connecting=false; state.connectCancel=nil; s.mu.Unlock(); s.unregisterAllTools(id); _=connected.Close(); return MCPServerView{},errors.New("integration service shut down during connection") }
	state.session=connected; state.connecting=false; state.connectCancel=nil; state.status="connected"
	state.tools=tools; state.resources=resources; state.prompts=prompts; state.lastConnectedAt=&now; state.lastError=""
	if info!=nil {
		state.protocolVersion=info.ProtocolVersion
		if info.ServerInfo!=nil { state.serverName=truncate(info.ServerInfo.Name,120); state.serverVersion=truncate(info.ServerInfo.Version,80) }
	}
	view:=s.viewLocked(config,state)
	emit:=s.emit
	s.mu.Unlock()
	if emit!=nil { emit("integrations:mcp:updated",view) }
	go s.monitor(id,connected)
	return view,nil
}

func (s *Service) DisconnectMCPServer(id string) error {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	return s.disconnectMCPServerLocked(id)
}

func (s *Service) disconnectMCPServerLocked(id string) error {
	config,ok:=s.store.Get(id); if !ok { return errors.New("MCP server was not found") }
	s.mu.Lock()
	state:=s.runtimeLocked(id)
	if state.connecting { s.mu.Unlock(); return errors.New("MCP server is still connecting") }
	active:=state.session
	if active==nil { state.status="disconnected"; s.mu.Unlock(); s.unregisterAllTools(id); s.publish(id); return nil }
	state.status="disconnecting"
	s.mu.Unlock()
	s.unregisterAllTools(id)
	err:=active.Close()
	s.mu.Lock()
	state=s.runtimeLocked(id)
	if state.session==active { state.session=nil }
	if err!=nil { state.status="error"; state.lastError="Disconnect failed: "+safeError(err) } else { state.status="disconnected"; state.lastError="" }
	view:=s.viewLocked(config,state); emit:=s.emit
	s.mu.Unlock()
	if emit!=nil { emit("integrations:mcp:updated",view) }
	return err
}

func (s *Service) RefreshMCPServer(id string) (MCPServerView,error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	s.mu.Lock(); closed:=s.closed; s.mu.Unlock()
	if closed { return MCPServerView{},errors.New("integration service is shutting down") }
	config,ok:=s.store.Get(id); if !ok { return MCPServerView{},errors.New("MCP server was not found") }
	s.mu.Lock(); state:=s.runtimeLocked(id); active:=state.session; s.mu.Unlock()
	if active==nil { return s.view(config),errors.New("connect the MCP server before refreshing its capabilities") }
	if !s.sessionIsCurrent(id,active) { return s.view(config),errors.New("MCP server disconnected before capability refresh") }
	ctx,cancel:=context.WithTimeout(context.Background(),discoveryTimeout); defer cancel()
	tools,resources,prompts,err:=discover(ctx,active,id)
	if err!=nil {
		s.mu.Lock(); state=s.runtimeLocked(id); state.lastError="Capability refresh failed: "+safeError(err); view:=s.viewLocked(config,state); emit:=s.emit; s.mu.Unlock()
		if emit!=nil { emit("integrations:mcp:updated",view) }
		return view,errors.New("MCP capability refresh failed")
	}
	if !s.sessionIsCurrent(id,active) { return s.view(config),errors.New("MCP server disconnected during capability refresh") }
	tools=s.syncDynamicTools(id,active,tools)
	s.mu.Lock(); state=s.runtimeLocked(id)
	if state.session!=active { s.mu.Unlock(); return MCPServerView{},errors.New("MCP server disconnected during capability refresh") }
	state.tools=tools; state.resources=resources; state.prompts=prompts; state.lastError=""
	view:=s.viewLocked(config,state); emit:=s.emit; s.mu.Unlock()
	if emit!=nil { emit("integrations:mcp:updated",view) }
	return view,nil
}

func (s *Service) monitor(id string, active session) {
	err:=active.Wait()
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	s.mu.Lock()
	if _,exists:=s.store.Get(id); !exists { s.mu.Unlock(); return }
	state:=s.runtimeLocked(id)
	unexpected:=false
	if state.session==active {
		state.session=nil
		if state.status=="disconnecting" { state.status="disconnected" } else if err!=nil { state.status="error"; state.lastError="Server process ended: "+safeError(err); unexpected=true } else { state.status="disconnected"; unexpected=true }
	}
	config,_:=s.store.Get(id)
	view:=s.viewLocked(config,state); emit:=s.emit
	s.mu.Unlock()
	if unexpected { s.unregisterAllTools(id) }
	if emit!=nil { emit("integrations:mcp:updated",view) }
}

func (s *Service) runtimeLocked(id string) *runtimeState {
	state:=s.runtimes[id]
	if state==nil { state=&runtimeState{status:"configured",tools:[]MCPToolInfo{},resources:[]MCPResourceInfo{},prompts:[]MCPPromptInfo{},registeredTools:make(map[string]struct{})}; s.runtimes[id]=state }
	return state
}

func (s *Service) view(config MCPServerConfig) MCPServerView {
	s.mu.Lock(); defer s.mu.Unlock()
	return s.viewLocked(config,s.runtimeLocked(config.ID))
}

func (s *Service) viewLocked(config MCPServerConfig,state *runtimeState) MCPServerView {
	if state.status=="" { state.status="configured" }
	return MCPServerView{Config:cloneConfig(config),Status:state.status,ServerName:state.serverName,ServerVersion:state.serverVersion,ProtocolVersion:state.protocolVersion,LastConnectedAt:state.lastConnectedAt,LastError:state.lastError,Tools:append([]MCPToolInfo(nil),state.tools...),Resources:append([]MCPResourceInfo(nil),state.resources...),Prompts:append([]MCPPromptInfo(nil),state.prompts...)}
}

func (s *Service) publish(id string) {
	config,ok:=s.store.Get(id); if !ok { return }
	view:=s.view(config)
	s.mu.Lock(); emit:=s.emit; s.mu.Unlock()
	if emit!=nil { emit("integrations:mcp:updated",view) }
}



func (s *Service) ReadMCPResource(serverID, uri string) (MCPResourcePreview, error) {
	if strings.TrimSpace(uri)=="" || len(uri)>2048 { return MCPResourcePreview{},errors.New("a valid resource URI is required") }
	if _,ok:=s.store.Get(serverID); !ok { return MCPResourcePreview{},errors.New("MCP server was not found") }
	s.mu.Lock()
	state:=s.runtimeLocked(serverID)
	active:=state.session
	allowed:=false
	for _,item:=range state.resources { if item.URI==uri { allowed=true; break } }
	s.mu.Unlock()
	if active==nil || !s.sessionIsCurrent(serverID,active) { return MCPResourcePreview{},errors.New("connect the MCP server before reading a resource") }
	if !allowed { return MCPResourcePreview{},errors.New("resource URI was not advertised by this MCP server") }
	ctx,cancel:=context.WithTimeout(context.Background(),discoveryTimeout); defer cancel()
	result,err:=active.ReadResource(ctx,&mcp.ReadResourceParams{URI:uri})
	if err!=nil { return MCPResourcePreview{},fmt.Errorf("read MCP resource: %s",safeError(err)) }
	if result==nil || len(result.Contents)==0 { return MCPResourcePreview{},errors.New("MCP server returned no resource content") }
	var builder strings.Builder
	mimeType:=""
	for _,content:=range result.Contents {
		if content==nil { continue }
		if len(content.Blob)>0 { return MCPResourcePreview{},errors.New("binary MCP resource preview is not supported") }
		if mimeType=="" { mimeType=truncate(content.MIMEType,120) }
		if builder.Len()+len(content.Text)>256*1024 { return MCPResourcePreview{},errors.New("MCP resource preview exceeds the 256 KiB limit") }
		builder.WriteString(content.Text)
	}
	if builder.Len()==0 { return MCPResourcePreview{},errors.New("MCP resource contains no previewable text") }
	if !s.sessionIsCurrent(serverID,active) { return MCPResourcePreview{},errors.New("MCP server disconnected while reading the resource") }
	return MCPResourcePreview{URI:uri,MIMEType:mimeType,Text:builder.String(),TrustNotice:"Untrusted content from an external MCP server. It has not been sent to an agent."},nil
}

func (s *Service) GetMCPServerPrompt(serverID, name string, arguments map[string]string) (MCPPromptPreview, error) {
	if strings.TrimSpace(name)=="" || len(name)>128 { return MCPPromptPreview{},errors.New("a valid prompt name is required") }
	if _,ok:=s.store.Get(serverID); !ok { return MCPPromptPreview{},errors.New("MCP server was not found") }
	s.mu.Lock()
	state:=s.runtimeLocked(serverID)
	active:=state.session
	var promptCopy MCPPromptInfo
	foundPrompt:=false
	for i:=range state.prompts { if state.prompts[i].Name==name { promptCopy=state.prompts[i]; promptCopy.Arguments=append([]MCPPromptArgument(nil),state.prompts[i].Arguments...); foundPrompt=true; break } }
	s.mu.Unlock()
	if active==nil || !s.sessionIsCurrent(serverID,active) { return MCPPromptPreview{},errors.New("connect the MCP server before previewing a prompt") }
	if !foundPrompt { return MCPPromptPreview{},errors.New("prompt was not advertised by this MCP server") }
	if len(arguments)>64 { return MCPPromptPreview{},errors.New("prompt accepts at most 64 arguments") }
	allowed:=make(map[string]bool,len(promptCopy.Arguments))
	for _,arg:=range promptCopy.Arguments { allowed[arg.Name]=true; if arg.Required { if _,ok:=arguments[arg.Name]; !ok { return MCPPromptPreview{},fmt.Errorf("required prompt argument %q is missing",arg.Name) } } }
	for key,value:=range arguments { if !allowed[key] { return MCPPromptPreview{},fmt.Errorf("unknown prompt argument %q",key) }; if len(value)>4096 { return MCPPromptPreview{},errors.New("prompt argument exceeds 4096 bytes") } }
	ctx,cancel:=context.WithTimeout(context.Background(),discoveryTimeout); defer cancel()
	result,err:=active.GetPrompt(ctx,&mcp.GetPromptParams{Name:name,Arguments:arguments})
	if err!=nil { return MCPPromptPreview{},fmt.Errorf("get MCP prompt: %s",safeError(err)) }
	if result==nil { return MCPPromptPreview{},errors.New("MCP server returned no prompt content") }
	encoded,err:=json.Marshal(result)
	if err!=nil || len(encoded)>64*1024 { return MCPPromptPreview{},errors.New("MCP prompt preview is invalid or exceeds 64 KiB") }
	if !s.sessionIsCurrent(serverID,active) { return MCPPromptPreview{},errors.New("MCP server disconnected while previewing the prompt") }
	return MCPPromptPreview{Name:name,Description:truncate(result.Description,2048),Content:encoded,TrustNotice:"Untrusted prompt content from an external MCP server. It has not been inserted into Chat or Agent context."},nil
}

func (s *Service) syncDynamicTools(serverID string, active session, tools []MCPToolInfo) []MCPToolInfo {
	s.mu.Lock()
	state:=s.runtimeLocked(serverID)
	old:=make(map[string]struct{},len(state.registeredTools))
	for id:=range state.registeredTools { old[id]=struct{}{} }
	authorization:=s.toolAuthorization
	s.mu.Unlock()
	next:=make(map[string]struct{})
	out:=append([]MCPToolInfo(nil),tools...)
	if authorization!=nil {
		for i:=range out {
			item:=&out[i]
			if _,ok:=old[item.ID]; ok { item.Registered=true; next[item.ID]=struct{}{}; continue }
			validator,err:=compileJSONSchemaValidator(item.InputSchema)
			if err!=nil { item.RegistrationError=safeError(err); continue }
			name:=item.Title
			if name=="" { name=item.Name }
			description:=item.Description
			if description=="" { description="External MCP tool "+item.Name }
			definition:=toolregistry.Definition{
				ID:item.ID, Name:truncate(name,120), Description:truncate(description,4096),
				InputSchema:append(json.RawMessage(nil),item.InputSchema...), Risk:toolregistry.RiskWrite,
				ExternalService:true, ExternalData:true, RequiresApproval:true, TimeoutMillis:60000,
			}
			remoteName:=item.Name
			handler:=func(ctx context.Context,input json.RawMessage)(json.RawMessage,error){
				if !s.sessionIsCurrent(serverID,active) { return nil,errors.New("MCP server is no longer connected") }
				var arguments map[string]any
				decoder:=json.NewDecoder(bytes.NewReader(input)); decoder.UseNumber()
				if err:=decoder.Decode(&arguments); err!=nil { return nil,errors.New("MCP tool arguments are not a valid JSON object") }
				var trailing any
				if err:=decoder.Decode(&trailing); !errors.Is(err,io.EOF) { return nil,errors.New("MCP tool arguments contain trailing JSON data") }
				if arguments==nil { return nil,errors.New("MCP tool arguments must be a JSON object") }
				result,err:=active.CallTool(ctx,&mcp.CallToolParams{Name:remoteName,Arguments:arguments})
				if err!=nil { return nil,fmt.Errorf("remote MCP tool call failed: %w",err) }
				if result==nil { return nil,errors.New("remote MCP server returned an empty tool result") }
				encoded,err:=json.Marshal(result)
				if err!=nil { return nil,errors.New("remote MCP result could not be encoded") }
				if len(encoded)>1<<20 { return nil,errors.New("remote MCP result exceeds the 1 MiB output limit") }
				return encoded,nil
			}
			if err:=authorization.RegisterDynamicTool(definition,validator,handler); err!=nil { item.RegistrationError=safeError(err); continue }
			item.Registered=true
			next[item.ID]=struct{}{}
		}
		for id:=range old { if _,keep:=next[id]; !keep { _=authorization.UnregisterDynamicTool(id) } }
	}
	s.mu.Lock()
	state=s.runtimeLocked(serverID)
	state.registeredTools=next
	s.mu.Unlock()
	return out
}

func (s *Service) unregisterAllTools(serverID string) {
	s.mu.Lock()
	state:=s.runtimeLocked(serverID)
	ids:=make([]string,0,len(state.registeredTools))
	for id:=range state.registeredTools { ids=append(ids,id) }
	state.registeredTools=make(map[string]struct{})
	authorization:=s.toolAuthorization
	s.mu.Unlock()
	if authorization!=nil { for _,id:=range ids { _=authorization.UnregisterDynamicTool(id) } }
}

func (s *Service) sessionIsCurrent(serverID string, active session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	state:=s.runtimes[serverID]
	return state!=nil && state.session==active && state.status=="connected"
}

func compileJSONSchemaValidator(raw json.RawMessage) (func(json.RawMessage) error,error) {
	if len(raw)==0 || len(raw)>maxSchemaBytes { return nil,errors.New("MCP tool schema is empty or exceeds 64 KiB") }
	var schema jsonschema.Schema
	if err:=json.Unmarshal(raw,&schema); err!=nil { return nil,fmt.Errorf("invalid MCP JSON schema: %w",err) }
	if schema.Type!="object" { return nil,errors.New("MCP tool schema root must be an object") }
	resolved,err:=schema.Resolve(nil)
	if err!=nil { return nil,fmt.Errorf("MCP tool schema could not be safely resolved: %w",err) }
	return func(input json.RawMessage) error {
		decoder:=json.NewDecoder(bytes.NewReader(input))
		var value any
		if err:=decoder.Decode(&value); err!=nil { return errors.New("tool input must be valid JSON") }
		var trailing any
		if err:=decoder.Decode(&trailing); !errors.Is(err,io.EOF) { return errors.New("tool input must contain exactly one JSON value") }
		if _,ok:=value.(map[string]any); !ok { return errors.New("tool input must be a JSON object") }
		if err:=resolved.Validate(value); err!=nil { return fmt.Errorf("tool input does not match the advertised schema: %w",err) }
		return nil
	},nil
}

func discover(ctx context.Context, active session, serverID string) ([]MCPToolInfo,[]MCPResourceInfo,[]MCPPromptInfo,error) {
	info:=active.InitializeResult()
	var tools []MCPToolInfo; var resources []MCPResourceInfo; var prompts []MCPPromptInfo
	if info==nil || info.Capabilities==nil { return tools,resources,prompts,errors.New("server did not return negotiated capabilities") }
	if info.Capabilities.Tools!=nil {
		cursor:=""
		for page:=0; page<20; page++ {
			result,err:=active.ListTools(ctx,&mcp.ListToolsParams{Cursor:cursor}); if err!=nil { return nil,nil,nil,fmt.Errorf("list tools: %w",err) }
			for _,tool:=range result.Tools {
				if tool==nil || strings.TrimSpace(tool.Name)=="" || len(tool.Name)>128 { continue }
				if len(tools)>=maxToolsPerServer { return nil,nil,nil,errors.New("server advertises more than 500 tools") }
				schema,err:=json.Marshal(tool.InputSchema); if err!=nil || len(schema)==0 || len(schema)>maxSchemaBytes { continue }
				var root map[string]json.RawMessage
				if json.Unmarshal(schema,&root)!=nil || root==nil { continue }
				var schemaType string
				if json.Unmarshal(root["type"],&schemaType)!=nil || schemaType!="object" { continue }
				serverIdentity:=""
				if info.ServerInfo!=nil { serverIdentity=info.ServerInfo.Name+"\x00"+info.ServerInfo.Version }
				digest:=sha256.Sum256([]byte(serverID+"\x00"+serverIdentity+"\x00"+tool.Name+"\x00"+tool.Description+"\x00"+string(schema)))
				item:=MCPToolInfo{ID:"mcp."+serverID+"."+hex.EncodeToString(digest[:8]),Name:truncate(tool.Name,128),Title:truncate(tool.Title,120),Description:truncate(tool.Description,2048),InputSchema:schema}
				if tool.Annotations!=nil { readOnly:=tool.Annotations.ReadOnlyHint; item.ReadOnlyHint=&readOnly; item.DestructiveHint=tool.Annotations.DestructiveHint }
				tools=append(tools,item)
			}
			if result.NextCursor=="" { break }; cursor=result.NextCursor
			if page==19 { return nil,nil,nil,errors.New("tool discovery pagination limit reached") }
		}
	}
	if info.Capabilities.Resources!=nil {
		cursor:=""
		for page:=0; page<20; page++ {
			result,err:=active.ListResources(ctx,&mcp.ListResourcesParams{Cursor:cursor}); if err!=nil { return nil,nil,nil,fmt.Errorf("list resources: %w",err) }
			for _,item:=range result.Resources { if item==nil || len(resources)>=maxResourcesPerServer { continue }; resources=append(resources,MCPResourceInfo{URI:truncate(item.URI,2048),Name:truncate(item.Name,128),Title:truncate(item.Title,120),Description:truncate(item.Description,2048),MIMEType:truncate(item.MIMEType,120),Size:item.Size}) }
			if result.NextCursor=="" { break }; cursor=result.NextCursor
			if page==19 { return nil,nil,nil,errors.New("resource discovery pagination limit reached") }
		}
	}
	if info.Capabilities.Prompts!=nil {
		cursor:=""
		for page:=0; page<20; page++ {
			result,err:=active.ListPrompts(ctx,&mcp.ListPromptsParams{Cursor:cursor}); if err!=nil { return nil,nil,nil,fmt.Errorf("list prompts: %w",err) }
			for _,item:=range result.Prompts {
				if item==nil || len(prompts)>=maxPromptsPerServer { continue }
				prompt:=MCPPromptInfo{Name:truncate(item.Name,128),Title:truncate(item.Title,120),Description:truncate(item.Description,2048)}
				for _,arg:=range item.Arguments { if arg!=nil && len(prompt.Arguments)<64 { prompt.Arguments=append(prompt.Arguments,MCPPromptArgument{Name:truncate(arg.Name,128),Title:truncate(arg.Title,120),Description:truncate(arg.Description,1024),Required:arg.Required}) } }
				prompts=append(prompts,prompt)
			}
			if result.NextCursor=="" { break }; cursor=result.NextCursor
			if page==19 { return nil,nil,nil,errors.New("prompt discovery pagination limit reached") }
		}
	}
	return tools,resources,prompts,nil
}

func truncate(value string,max int) string {
	value=strings.TrimSpace(value)
	if len(value)>max { value=value[:max]; for !utf8.ValidString(value) { value=value[:len(value)-1] } }
	return value
}

func safeError(err error) string {
	if err==nil { return "" }
	message:=strings.TrimSpace(err.Error())
	if len(message)>500 { message=message[:500] }
	if strings.Contains(strings.ToLower(message),"stderr") { return "MCP process or protocol error" }
	return message
}

func newID() (string,error) {
	var raw [16]byte
	if _,err:=rand.Read(raw[:]); err!=nil { return "",fmt.Errorf("generate MCP server ID: %w",err) }
	return hex.EncodeToString(raw[:]),nil
}

var _ io.Writer = (*boundedBuffer)(nil)
