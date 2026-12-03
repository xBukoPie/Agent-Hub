<script lang="ts">
  import { onMount } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { Plus, Plug, RefreshCw, Power, Trash2, Pencil, X, ShieldCheck, Terminal, Globe } from '@lucide/svelte';
  import {
    listMCPServers, saveMCPServer, removeMCPServer, connectMCPServer,
    disconnectMCPServer, refreshMCPServer,
    type MCPServerView, type MCPServerConfig, type MCPResourcePreview, type MCPPromptPreview,
    readMCPResource, getMCPServerPrompt, discoverCLIAgents,
    type CLIAgentInfo
  } from './backend';

  let servers: MCPServerView[] = [];
  let loading = true;
  let busyId = '';
  let error = '';
  let formOpen = false;
  let editingId = '';
  let pendingRemoveId = '';
  let expandedId = '';
  let resourcePreview: MCPResourcePreview | null = null;
  let promptPreview: MCPPromptPreview | null = null;
  let previewBusy = '';
  let promptArgs: Record<string, string> = {};
  let cliAgents: CLIAgentInfo[] = [];
  let cliLoading = false;
  let cliChecked = false;
  let draft = { name: '', command: '', argsText: '', workingDirectory: '', enabled: true };

  async function loadServers() {
    loading = true;
    error = '';
    try { servers = await listMCPServers(); }
    catch (cause) { error = cause instanceof Error ? cause.message : 'Could not load MCP servers.'; }
    finally { loading = false; }
  }

  onMount(() => {
    void loadServers();
    try {
      return Events.On('integrations:mcp:updated', (event) => {
        const updated = event.data as MCPServerView;
        if (!updated?.config?.id) return;
        const index = servers.findIndex((item) => item.config.id === updated.config.id);
        if (index < 0) servers = [...servers, updated];
        else servers = servers.map((item) => item.config.id === updated.config.id ? updated : item);
      });
    } catch { return () => {}; }
  });

  function openNewForm() {
    editingId = '';
    draft = { name: '', command: '', argsText: '', workingDirectory: '', enabled: true };
    formOpen = true;
    error = '';
  }

  function openEditForm(server: MCPServerView) {
    editingId = server.config.id;
    draft = {
      name: server.config.name,
      command: server.config.command,
      argsText: (server.config.args ?? []).join('\n'),
      workingDirectory: server.config.workingDirectory ?? '',
      enabled: server.config.enabled
    };
    formOpen = true;
    error = '';
  }

  async function saveServer() {
    busyId = 'save';
    error = '';
    try {
      const config: MCPServerConfig = {
        id: editingId,
        name: draft.name.trim(),
        command: draft.command.trim(),
        args: draft.argsText.split(/\r?\n/).filter((line) => line.length > 0),
        workingDirectory: draft.workingDirectory.trim(),
        enabled: draft.enabled
      };
      const saved = await saveMCPServer(config);
      const index = servers.findIndex((item) => item.config.id === saved.config.id);
      servers = index < 0 ? [...servers, saved] : servers.map((item) => item.config.id === saved.config.id ? saved : item);
      formOpen = false;
    } catch (cause) { error = cause instanceof Error ? cause.message : 'Could not save MCP server.'; }
    finally { busyId = ''; }
  }

  async function connect(server: MCPServerView) {
    busyId = server.config.id; error = '';
    try { updateServer(await connectMCPServer(server.config.id)); }
    catch (cause) { error = cause instanceof Error ? cause.message : 'Could not connect MCP server.'; await loadServers(); }
    finally { busyId = ''; }
  }

  async function disconnect(server: MCPServerView) {
    busyId = server.config.id; error = '';
    try { await disconnectMCPServer(server.config.id); await loadServers(); }
    catch (cause) { error = cause instanceof Error ? cause.message : 'Could not disconnect MCP server.'; await loadServers(); }
    finally { busyId = ''; }
  }

  async function refresh(server: MCPServerView) {
    busyId = server.config.id; error = '';
    try { updateServer(await refreshMCPServer(server.config.id)); }
    catch (cause) { error = cause instanceof Error ? cause.message : 'Could not refresh server capabilities.'; await loadServers(); }
    finally { busyId = ''; }
  }

  async function remove(server: MCPServerView) {
    busyId = server.config.id; error = '';
    try {
      await removeMCPServer(server.config.id);
      servers = servers.filter((item) => item.config.id !== server.config.id);
      pendingRemoveId = '';
    } catch (cause) { error = cause instanceof Error ? cause.message : 'Could not remove MCP server.'; }
    finally { busyId = ''; }
  }

  function updateServer(server: MCPServerView) {
    servers = servers.map((item) => item.config.id === server.config.id ? server : item);
  }


  async function detectCLIAgents() {
    cliLoading = true;
    error = '';
    try { cliAgents = await discoverCLIAgents(); cliChecked = true; }
    catch (cause) { error = cause instanceof Error ? cause.message : 'Could not detect CLI agents.'; }
    finally { cliLoading = false; }
  }

  function promptArgKey(serverId: string, promptName: string, argumentName: string) {
    return serverId + ':' + promptName + ':' + argumentName;
  }

  function setPromptArg(serverId: string, promptName: string, argumentName: string, value: string) {
    promptArgs = { ...promptArgs, [promptArgKey(serverId, promptName, argumentName)]: value };
  }

  async function previewResource(server: MCPServerView, resource: MCPServerView['resources'][number]) {
    previewBusy = server.config.id + ':' + resource.uri;
    error = '';
    try {
      resourcePreview = await readMCPResource(server.config.id, resource.uri);
      promptPreview = null;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not preview MCP resource.';
    } finally { previewBusy = ''; }
  }

  async function previewPrompt(server: MCPServerView, prompt: MCPServerView['prompts'][number]) {
    previewBusy = server.config.id + ':' + prompt.name;
    error = '';
    const args: Record<string, string> = {};
    for (const argument of prompt.arguments ?? []) {
      const value = promptArgs[promptArgKey(server.config.id, prompt.name, argument.name)];
      if (value !== undefined) args[argument.name] = value;
    }
    try {
      promptPreview = await getMCPServerPrompt(server.config.id, prompt.name, args);
      resourcePreview = null;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not preview MCP prompt.';
    } finally { previewBusy = ''; }
  }

  function statusLabel(status: string) {
    return status.replaceAll('_', ' ');
  }
</script>

<section class="content-page integrations-page">
  <div class="page-heading-row">
    <div>
      <div class="eyebrow"><span></span> TOOL ECOSYSTEM</div>
      <h1>Integrations</h1>
      <p>Manage external tool connections and inspect their advertised capabilities.</p>
    </div>
    <button class="primary-action" onclick={openNewForm}><Plus size={16} /> Add MCP server</button>
  </div>

  <div class="integration-intro">
    <ShieldCheck size={18} />
    <div><strong>Connections do not grant agent permissions</strong><p>Saving a server does not launch it. Connecting only discovers metadata; tools remain unavailable to an agent until you grant that exact tool in its Agent permissions. External calls require user approval.</p></div>
  </div>

  {#if error}<p class="integration-error" role="alert">{error}</p>{/if}

  {#if formOpen}
    <form class="integration-form" onsubmit={(event) => { event.preventDefault(); void saveServer(); }}>
      <div class="integration-form-heading"><div><span class="panel-kicker">{editingId ? 'EDIT CONNECTION' : 'NEW CONNECTION'}</span><h2>{editingId ? 'Edit MCP server' : 'Add MCP server'}</h2></div><button type="button" class="icon-button" aria-label="Close form" onclick={() => formOpen = false}><X size={16} /></button></div>
      <label>Display name<input bind:value={draft.name} maxlength="80" required placeholder="Local filesystem server" /></label>
      <label>Executable<input bind:value={draft.command} maxlength="512" required placeholder="npx, node, python, or an executable path" /></label>
      <label>Arguments <small>Enter one argument per line. Each line is passed as a separate argument; no shell is used.</small><textarea bind:value={draft.argsText} rows="4" placeholder="-y&#10;@modelcontextprotocol/server-filesystem&#10;C:\Users\You\Documents"></textarea></label>
      <label>Working directory <small>Optional absolute directory used as the process working directory.</small><input bind:value={draft.workingDirectory} maxlength="512" placeholder="C:\Projects\my-mcp-server" /></label>
      <label class="integration-enabled"><input type="checkbox" bind:checked={draft.enabled} /> Enable this server for manual connection</label>
      <p class="integration-footnote">MCP child processes receive a limited allowlist of operating-system environment variables; Agent Hub secrets are not inherited. Credential references are not configurable yet. Do not place API keys or other secrets in command arguments.</p>
      <div class="integration-form-actions"><button type="button" class="subtle-button" onclick={() => formOpen = false}>Cancel</button><button class="primary-action" type="submit" disabled={busyId === 'save'}>{busyId === 'save' ? 'Saving…' : 'Save configuration'}</button></div>
    </form>
  {/if}

  {#if loading}
    <div class="integration-empty">Loading saved MCP server configurations…</div>
  {:else if servers.length === 0}
    <div class="integration-empty"><Plug size={24} /><strong>No MCP servers configured</strong><p>Add a local MCP server to connect and inspect its available tools, resources, and prompts.</p><button class="subtle-button" onclick={openNewForm}><Plus size={15} /> Add first server</button></div>
  {:else}
    <div class="integration-server-list">
      {#each servers as server}
        <article class="integration-server-card">
          <div class="integration-server-heading">
            <div class="integration-server-title"><span class:connected={server.status === 'connected'} class="integration-status-dot"></span><div><h2>{server.config.name}</h2><p>{server.config.command} · {server.config.args.length} arguments</p></div></div>
            <span class="integration-status">{statusLabel(server.status)}</span>
          </div>
          {#if server.serverName}<p class="integration-server-version">{server.serverName}{server.serverVersion ? ' · ' + server.serverVersion : ''}{server.protocolVersion ? ' · MCP ' + server.protocolVersion : ''}</p>{/if}
          <div class="integration-server-stats"><span>{server.tools.length} tools</span><span>{server.resources.length} resources</span><span>{server.prompts.length} prompts</span><span>{server.config.enabled ? 'Enabled' : 'Disabled'}</span></div>
          {#if server.lastError}<p class="integration-error">{server.lastError}</p>{/if}
          <div class="integration-server-actions">
            {#if server.status === 'connected'}
              <button class="subtle-button" disabled={busyId === server.config.id} onclick={() => void refresh(server)}><RefreshCw size={14} /> {busyId === server.config.id ? 'Working…' : 'Refresh'}</button>
              <button class="subtle-button" disabled={busyId === server.config.id} onclick={() => void disconnect(server)}><Power size={14} /> Disconnect</button>
            {:else}
              <button class="primary-action" disabled={busyId === server.config.id || !server.config.enabled || server.status === 'connecting' || server.status === 'disconnecting'} onclick={() => void connect(server)}><Plug size={14} /> {server.status === 'connecting' ? 'Connecting…' : 'Connect'}</button>
            {/if}
            <button class="subtle-button" disabled={busyId === server.config.id || server.status === 'connected' || server.status === 'connecting'} onclick={() => openEditForm(server)}><Pencil size={14} /> Edit</button>
            <button class="subtle-button danger-text" disabled={busyId === server.config.id || server.status === 'connecting'} onclick={() => pendingRemoveId = pendingRemoveId === server.config.id ? '' : server.config.id}><Trash2 size={14} /> Remove</button>
          </div>
          {#if pendingRemoveId === server.config.id}
            <div class="integration-remove-confirm"><span>Remove this configuration and close its connection?</span><button class="subtle-button" onclick={() => pendingRemoveId = ''}>Cancel</button><button class="danger-action" disabled={busyId === server.config.id} onclick={() => void remove(server)}>Confirm remove</button></div>
          {/if}
          {#if server.tools.length || server.resources.length || server.prompts.length}
            <details class="integration-capabilities" open={expandedId === server.config.id} ontoggle={(event) => { if ((event.currentTarget as HTMLDetailsElement).open) expandedId = server.config.id; else if (expandedId === server.config.id) expandedId = ''; }}>
              <summary>Inspect discovered metadata</summary>
              {#if server.tools.length}
                <h3>Tools · {server.tools.length}</h3>
                {#each server.tools as tool}
                  <div class="integration-capability"><strong>{tool.title || tool.name}</strong><small>{tool.name} · {tool.id}</small><p>{tool.description || 'No description provided.'}</p><code>{JSON.stringify(tool.inputSchema)}</code><em>{tool.registered ? "Authorization bridge ready · grant this tool to an agent before use" : tool.registrationError ? "Not registered: " + tool.registrationError : "Metadata only · not executable"}</em></div>
                {/each}
              {/if}
              {#if server.resources.length}
                <h3>Resources · {server.resources.length}</h3>
                {#each server.resources as resource}
                  <div class="integration-capability"><strong>{resource.title || resource.name}</strong><small>{resource.uri}{resource.mimeType ? ' · ' + resource.mimeType : ''}</small><p>{resource.description || 'No description provided.'}</p><button class="subtle-button" disabled={previewBusy === server.config.id + ':' + resource.uri} onclick={() => void previewResource(server, resource)}>{previewBusy === server.config.id + ':' + resource.uri ? 'Reading…' : 'Preview text'}</button></div>
                {/each}
              {/if}
              {#if server.prompts.length}
                <h3>Prompts · {server.prompts.length}</h3>
                {#each server.prompts as prompt}
                  <div class="integration-capability"><strong>{prompt.title || prompt.name}</strong><small>{prompt.name}</small><p>{prompt.description || 'No description provided.'}</p>{#each prompt.arguments ?? [] as arg}<label class="prompt-argument">{arg.name}{arg.required ? ' · required' : ''}<input value={promptArgs[promptArgKey(server.config.id, prompt.name, arg.name)] ?? ''} oninput={(event) => setPromptArg(server.config.id, prompt.name, arg.name, event.currentTarget.value)} maxlength="4096" /></label>{/each}<button class="subtle-button" disabled={previewBusy === server.config.id + ':' + prompt.name} onclick={() => void previewPrompt(server, prompt)}>{previewBusy === server.config.id + ':' + prompt.name ? 'Previewing…' : 'Preview prompt'}</button></div>
                {/each}
              {/if}
            </details>
          {/if}
        </article>
      {/each}
    </div>
  {/if}


  {#if resourcePreview || promptPreview}
    <section class="integration-preview">
      <div class="integration-form-heading"><div><span class="panel-kicker">EXTERNAL CONTENT PREVIEW</span><h2>{resourcePreview ? resourcePreview.uri : promptPreview?.name}</h2></div><button class="icon-button" aria-label="Close preview" onclick={() => { resourcePreview = null; promptPreview = null; }}><X size={16} /></button></div>
      <p>{resourcePreview?.trustNotice || promptPreview?.trustNotice}</p>
      {#if resourcePreview}<pre>{resourcePreview.text}</pre>{:else if promptPreview}<pre>{JSON.stringify(promptPreview.content, null, 2)}</pre>{/if}
    </section>
  {/if}

  <div class="integration-future-grid">
    <article class="cli-discovery-card"><Terminal size={18} /><div><strong>CLI agents</strong><p>Detect known coding-agent executables on PATH. Detection does not run a CLI, inspect its version, authenticate, or execute tasks.</p>{#if cliChecked}<div class="cli-agent-list">{#each cliAgents as cli}<div class="cli-agent-row"><span class:found={cli.detected} class="integration-status-dot"></span><div><strong>{cli.name}</strong><small>{cli.detected ? cli.path : cli.executable + ' not found on PATH'}</small></div><em>{cli.detected ? 'Detected · not executed' : 'Not detected'}</em></div>{/each}</div>{/if}<button class="subtle-button" disabled={cliLoading} onclick={() => void detectCLIAgents()}>{cliLoading ? 'Checking PATH…' : cliChecked ? 'Check again' : 'Detect CLI agents'}</button></div><span>Discovery only</span></article>
    <article><Globe size={18} /><div><strong>External applications</strong><p>Applications that expose an MCP server can be connected above; their tools use the same per-agent grants and approval gate. Apps without MCP need a dedicated, scoped adapter. Generic unrestricted desktop control is not supported.</p></div><span>MCP compatible</span></article>
  </div>
</section>

<style>
  .integrations-page { display: grid; gap: 18px; }
  .integration-intro { display:flex; gap:12px; align-items:flex-start; padding:15px 17px; border:1px solid var(--border-subtle); border-radius:12px; background:var(--surface-raised); color:var(--text-secondary); }
  .integration-intro :global(svg) { flex:0 0 auto; color:var(--accent); margin-top:2px; }
  .integration-intro strong { display:block; color:var(--text-primary); font-size:13px; }
  .integration-intro p { margin:4px 0 0; font-size:12px; line-height:1.5; }
  .integration-error { color:var(--danger, #e07b76); font-size:12px; margin:8px 0; overflow-wrap:anywhere; }
  .integration-form { display:grid; gap:13px; padding:18px; border:1px solid var(--border-subtle); border-radius:14px; background:var(--surface-raised); }
  .integration-form-heading,.integration-form-actions,.integration-server-heading,.integration-server-actions,.integration-remove-confirm { display:flex; align-items:center; justify-content:space-between; gap:10px; flex-wrap:wrap; }
  .integration-form-heading h2 { margin:4px 0 0; font-size:17px; }
  .integration-form label { display:grid; gap:6px; color:var(--text-primary); font-size:12px; font-weight:600; }
  .integration-form label small { color:var(--text-muted); font-weight:400; }
  .integration-form input:not([type=checkbox]),.integration-form textarea { width:100%; min-width:0; box-sizing:border-box; border:1px solid var(--border-subtle); border-radius:8px; background:var(--surface); color:var(--text-primary); padding:10px 11px; font:inherit; font-weight:400; }
  .integration-form textarea { resize:vertical; font-family:ui-monospace,monospace; }
  .integration-enabled { display:flex !important; flex-direction:row; align-items:center; gap:9px !important; }
  .integration-enabled input { accent-color:var(--accent); }
  .integration-footnote { margin:0; color:var(--text-muted); font-size:11px; line-height:1.5; }
  .integration-form-actions { justify-content:flex-end; }
  .integration-empty { display:grid; justify-items:center; gap:9px; padding:36px 20px; text-align:center; border:1px dashed var(--border-subtle); border-radius:14px; color:var(--text-secondary); }
  .integration-empty strong { color:var(--text-primary); }
  .integration-empty p { max-width:440px; margin:0; font-size:12px; }
  .integration-server-list { display:grid; gap:12px; }
  .integration-server-card { min-width:0; padding:17px; border:1px solid var(--border-subtle); border-radius:13px; background:var(--surface-raised); }
  .integration-server-title { display:flex; align-items:center; gap:11px; min-width:0; }
  .integration-server-title h2 { margin:0; font-size:14px; }
  .integration-server-title p { margin:4px 0 0; color:var(--text-muted); font-size:11px; overflow-wrap:anywhere; }
  .integration-status-dot { width:8px; height:8px; flex:0 0 auto; border-radius:50%; background:var(--text-muted); }
  .integration-status-dot.connected { background:#54b88a; box-shadow:0 0 0 3px #54b88a22; }
  .integration-status { padding:4px 8px; border:1px solid var(--border-subtle); border-radius:20px; color:var(--text-secondary); font-size:10px; text-transform:capitalize; }
  .integration-server-version { margin:12px 0 0; color:var(--text-secondary); font-size:11px; }
  .integration-server-stats { display:flex; gap:8px 15px; flex-wrap:wrap; margin:13px 0; color:var(--text-muted); font-size:11px; }
  .integration-server-actions { justify-content:flex-start; margin-top:12px; }
  .danger-text { color:var(--danger, #e07b76); }
  .integration-remove-confirm { justify-content:flex-start; margin-top:12px; padding:10px; border-radius:8px; background:var(--surface); font-size:11px; }
  .integration-capabilities { margin-top:14px; border-top:1px solid var(--border-subtle); padding-top:12px; }
  .integration-capabilities summary { cursor:pointer; color:var(--text-secondary); font-size:12px; }
  .integration-capabilities h3 { margin:14px 0 7px; font-size:11px; color:var(--text-muted); text-transform:uppercase; letter-spacing:.06em; }
  .integration-capability { display:grid; gap:4px; padding:10px 0; border-top:1px solid var(--border-subtle); min-width:0; }
  .integration-capability strong { color:var(--text-primary); font-size:12px; }
  .integration-capability small,.integration-capability p,.integration-capability em { color:var(--text-muted); font-size:11px; overflow-wrap:anywhere; }
  .integration-capability p { margin:2px 0; }
  .integration-capability code { display:block; max-height:90px; overflow:auto; white-space:pre-wrap; overflow-wrap:anywhere; padding:8px; border-radius:6px; background:var(--surface); color:var(--text-secondary); font-size:10px; }
  .integration-capability em { font-style:normal; color:var(--accent); }
  .prompt-argument { display:grid; gap:4px; color:var(--text-muted); font-size:10px; }
  .prompt-argument input { max-width:420px; border:1px solid var(--border-subtle); border-radius:6px; background:var(--surface); color:var(--text-primary); padding:7px 8px; font:inherit; }
  .integration-preview { display:grid; gap:10px; padding:16px; border:1px solid var(--border-subtle); border-radius:12px; background:var(--surface-raised); }
  .integration-preview h2 { margin:4px 0 0; font-size:14px; overflow-wrap:anywhere; }
  .integration-preview p { margin:0; color:var(--text-muted); font-size:11px; }
  .integration-preview pre { max-height:360px; overflow:auto; margin:0; padding:12px; border-radius:8px; background:var(--surface); color:var(--text-secondary); white-space:pre-wrap; overflow-wrap:anywhere; font-size:11px; }
  .integration-future-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:12px; }
  .integration-future-grid article { display:flex; gap:10px; align-items:flex-start; padding:14px; border:1px solid var(--border-subtle); border-radius:12px; color:var(--text-muted); }
  .integration-future-grid article :global(svg) { flex:0 0 auto; margin-top:2px; }
  .integration-future-grid strong { color:var(--text-primary); font-size:12px; }
  .integration-future-grid p { margin:4px 0 0; font-size:11px; line-height:1.45; }
  .integration-future-grid span { margin-left:auto; font-size:10px; }
  .cli-discovery-card { flex-wrap:wrap; }
  .cli-discovery-card > div { flex:1; min-width:220px; }
  .cli-discovery-card button { margin-top:10px; }
  .cli-agent-list { display:grid; gap:7px; margin-top:12px; }
  .cli-agent-row { display:flex; align-items:center; gap:8px; padding:8px; border:1px solid var(--border-subtle); border-radius:8px; }
  .cli-agent-row > div { display:grid; gap:3px; }
  .cli-agent-row small { color:var(--text-muted); font-size:10px; overflow-wrap:anywhere; }
  .cli-agent-row em { margin-left:auto; color:var(--text-muted); font-size:10px; font-style:normal; }
  .integration-status-dot.found { background:#54b88a; }
  @media(max-width:760px) { .integration-future-grid { grid-template-columns:1fr; } }
</style>
