<script lang="ts">
  import { onMount } from 'svelte';
  import { BookOpen, Check, ChevronRight, FileText, Folder, Plus, RefreshCw, Search, ShieldCheck, Trash2, X } from '@lucide/svelte';
  import {
    associateVaultWithProject, getProjectVaultAssociations, listProjectMarkdown, listProjects,
    listVaults, listVaultTree, readProjectMarkdown, registerVault, removeVaultFromProject,
    selectVaultDirectory, setProjectVaultScopes, unregisterVault, verifyVault,
    getProjectVaultIndexStatus, indexProjectVault, searchProjectKnowledge,
    type KnowledgeIndexStatus, type KnowledgeSearchResult, type MarkdownFile, type Project, type ProjectVaultAssociation, type Vault, type VaultTreeEntry
  } from './backend';

  export let backendAvailable = false;
  export let initialProjectId = '';

  let loading = true;
  let busy = false;
  let error = '';
  let notice = '';
  let projects: Project[] = [];
  let vaults: Vault[] = [];
  let associations: ProjectVaultAssociation[] = [];
  let selectedProject: Project | undefined;
  let selectedVault: Vault | undefined;
  let selectedAssociation: ProjectVaultAssociation | undefined;
  let treeSegments: string[] = [];
  let availableVaults: Vault[] = [];
  let selectedProjectId = '';
  let attachVaultId = '';
  let selectedVaultId = '';
  let treePath = '.';
  let treeEntries: VaultTreeEntry[] = [];
  let treeLoading = false;
  let draftScopes: string[] = [];
  let markdownFiles: MarkdownFile[] = [];
  let markdownLoading = false;
  let selectedNotePath = '';
  let noteContent = '';
  let noteLoading = false;
  let indexStatus: KnowledgeIndexStatus | null = null;
  let indexLoading = false;
  let searchQuery = '';
  let searchResults: KnowledgeSearchResult[] = [];
  let searchStaleEntries = 0;
  let searching = false;
  let newVaultPath = '';
  let newVaultName = '';
  let showRegisterForm = false;
  let confirmUnregisterId = '';
  let confirmDetachId = '';

  $: selectedProject = projects.find((item) => item.id === selectedProjectId);
  $: selectedVault = vaults.find((item) => item.id === selectedVaultId);
  $: selectedAssociation = associations.find((item) => item.vaultId === selectedVaultId);
  $: treeSegments = treePath === '.' ? [] : treePath.split('/');
  $: availableVaults = vaults.filter((vault) => !associations.some((item) => item.vaultId === vault.id) && vault.status === 'available');

  onMount(() => {
    if (backendAvailable) void initialize();
    else loading = false;
  });

  async function initialize() {
    loading = true;
    error = '';
    try {
      const [projectItems, vaultItems] = await Promise.all([listProjects(true), listVaults()]);
      projects = projectItems;
      vaults = vaultItems;
      selectedProjectId = projectItems.some((item) => item.id === initialProjectId)
        ? initialProjectId
        : (projectItems[0]?.id ?? '');
      if (selectedProjectId) await loadAssociations();
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      loading = false;
    }
  }

  function messageOf(cause: unknown): string {
    return cause instanceof Error ? cause.message : String(cause || 'The operation failed.');
  }

  async function refreshVaults() {
    vaults = await listVaults();
  }

  async function handleProjectChange() {
    associations = [];
    selectedVaultId = '';
    markdownFiles = [];
    selectedNotePath = '';
    noteContent = '';
    indexStatus = null;
    searchQuery = '';
    searchResults = [];
    searchStaleEntries = 0;
    if (selectedProjectId) await loadAssociations();
  }

  async function loadAssociations() {
    try {
      associations = await getProjectVaultAssociations(selectedProjectId);
      if (!associations.some((item) => item.vaultId === selectedVaultId)) {
        selectedVaultId = associations[0]?.vaultId ?? '';
      }
      if (selectedVaultId) {
        const association = associations.find((item) => item.vaultId === selectedVaultId);
        draftScopes = [...(association?.scopes ?? [])];
        await Promise.all([loadTree('.'), loadMarkdown(), loadIndexStatus()]);
      } else {
        treeEntries = [];
        markdownFiles = [];
        indexStatus = null;
      }
    } catch (cause) {
      error = messageOf(cause);
    }
  }

  async function chooseVaultFolder() {
    error = '';
    try {
      const path = await selectVaultDirectory();
      if (!path) return;
      newVaultPath = path;
      const parts = path.replace(/\\/g, '/').split('/').filter(Boolean);
      newVaultName = parts[parts.length - 1] || 'My Vault';
      showRegisterForm = true;
    } catch (cause) {
      error = messageOf(cause);
    }
  }

  async function saveNewVault() {
    if (!newVaultPath.trim()) return;
    busy = true;
    error = '';
    try {
      const created = await registerVault(newVaultName.trim(), newVaultPath);
      await refreshVaults();
      selectedVaultId = created.id;
      newVaultPath = '';
      newVaultName = '';
      showRegisterForm = false;
      notice = 'Vault registered. Its files were not modified.';
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      busy = false;
    }
  }

  async function verifySelectedVault(id: string) {
    busy = true;
    error = '';
    try {
      const updated = await verifyVault(id);
      vaults = vaults.map((item) => item.id === id ? updated : item);
      notice = 'Vault status refreshed.';
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      busy = false;
    }
  }

  async function removeSelectedVault(id: string) {
    busy = true;
    error = '';
    try {
      await unregisterVault(id);
      await refreshVaults();
      if (selectedVaultId === id) selectedVaultId = '';
      confirmUnregisterId = '';
      notice = 'Vault removed from the registry. Its folder and files remain untouched.';
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      busy = false;
    }
  }

  async function attachVault() {
    if (!selectedProjectId || !attachVaultId) return;
    busy = true;
    error = '';
    try {
      const association = await associateVaultWithProject(selectedProjectId, attachVaultId);
      associations = [...associations, association];
      selectedVaultId = association.vaultId;
      indexStatus = null;
      attachVaultId = '';
      draftScopes = [];
      await Promise.all([loadTree('.'), loadMarkdown(), loadIndexStatus()]);
      notice = 'Vault linked. Access remains blocked until you select allowed paths.';
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      busy = false;
    }
  }

  async function detachVault(id: string) {
    busy = true;
    error = '';
    try {
      await removeVaultFromProject(selectedProjectId, id);
      associations = associations.filter((item) => item.vaultId !== id);
      searchResults = searchResults.filter((item) => item.vaultId !== id);
      confirmDetachId = '';
      if (selectedVaultId === id) {
        selectedVaultId = associations[0]?.vaultId ?? '';
        draftScopes = [...(associations.find((item) => item.vaultId === selectedVaultId)?.scopes ?? [])];
        if (selectedVaultId) await Promise.all([loadTree('.'), loadMarkdown(), loadIndexStatus()]);
        else { treeEntries = []; markdownFiles = []; noteContent = ''; indexStatus = null; }
      }
      notice = 'Vault detached. The registered Vault and its files were not changed.';
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      busy = false;
    }
  }

  async function selectAssociatedVault(id: string) {
    selectedVaultId = id;
    indexStatus = null;
    const association = associations.find((item) => item.vaultId === id);
    draftScopes = [...(association?.scopes ?? [])];
    treePath = '.';
    selectedNotePath = '';
    noteContent = '';
    await Promise.all([loadTree('.'), loadMarkdown(), loadIndexStatus()]);
  }

  async function searchKnowledge() {
    if (!selectedProjectId || !searchQuery.trim()) return;
    searching = true;
    error = '';
    try {
      const response = await searchProjectKnowledge(selectedProjectId, searchQuery, 8);
      searchResults = response.results;
      searchStaleEntries = response.staleEntries;
    } catch (cause) {
      error = messageOf(cause);
      searchResults = [];
      searchStaleEntries = 0;
    } finally {
      searching = false;
    }
  }

  async function openSearchResult(result: KnowledgeSearchResult) {
    await selectAssociatedVault(result.vaultId);
    await openNote({ relativePath: result.relativePath, size: 0, modifiedAt: '' });
  }

  async function loadIndexStatus() {
    if (!selectedProjectId || !selectedVaultId) {
      indexStatus = null;
      return;
    }
    indexLoading = true;
    try {
      indexStatus = await getProjectVaultIndexStatus(selectedProjectId, selectedVaultId);
    } catch (cause) {
      error = messageOf(cause);
      indexStatus = null;
    } finally {
      indexLoading = false;
    }
  }

  async function refreshIndex() {
    if (!selectedProjectId || !selectedVaultId || !selectedAssociation?.scopes.length || !scopesMatchSaved()) return;
    busy = true;
    indexLoading = true;
    error = '';
    try {
      const result = await indexProjectVault(selectedProjectId, selectedVaultId);
      indexStatus = await getProjectVaultIndexStatus(selectedProjectId, selectedVaultId);
      notice = `Index refreshed: ${result.added} added, ${result.updated} updated, ${result.unchanged} unchanged, ${result.removed} removed.`;
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      busy = false;
      indexLoading = false;
    }
  }

  async function loadTree(path: string) {
    if (!selectedVaultId) return;
    treeLoading = true;
    treePath = path || '.';
    try {
      treeEntries = await listVaultTree(selectedVaultId, treePath);
    } catch (cause) {
      error = messageOf(cause);
      treeEntries = [];
    } finally {
      treeLoading = false;
    }
  }

  function scopeIsInherited(path: string): boolean {
    return draftScopes.some((scope) => scope === '.' || (scope !== path && path.startsWith(scope + '/')));
  }

  function scopeIsSelected(path: string): boolean {
    return draftScopes.some((scope) => scope === '.' || scope === path || path.startsWith(scope + '/'));
  }

  function scopesMatchSaved(): boolean {
    const saved = selectedAssociation?.scopes ?? [];
    return saved.length === draftScopes.length && saved.every((scope) => draftScopes.includes(scope));
  }

  function toggleScope(path: string, checked: boolean) {
    if (checked) {
      if (path === '.') draftScopes = ['.'];
      else draftScopes = [...draftScopes.filter((item) => item !== '.'), path];
    } else {
      draftScopes = draftScopes.filter((item) => item !== path);
    }
  }

  async function saveScopes() {
    if (!selectedProjectId || !selectedVaultId) return;
    busy = true;
    error = '';
    try {
      const updated = await setProjectVaultScopes(selectedProjectId, selectedVaultId, draftScopes);
      associations = associations.map((item) => item.vaultId === selectedVaultId ? updated : item);
      searchResults = [];
      searchStaleEntries = 0;
      await Promise.all([loadMarkdown(), loadIndexStatus()]);
      notice = draftScopes.length ? 'Project access scopes saved. The previous index was cleared and must be rebuilt.' : 'All access to this Vault is blocked for the selected Project.';
    } catch (cause) {
      error = messageOf(cause);
    } finally {
      busy = false;
    }
  }

  async function loadMarkdown() {
    if (!selectedProjectId || !selectedVaultId) return;
    const currentAssociation = associations.find((item) => item.vaultId === selectedVaultId);
    if (!currentAssociation || currentAssociation.scopes.length === 0) {
      markdownFiles = [];
      selectedNotePath = '';
      noteContent = '';
      markdownLoading = false;
      return;
    }
    markdownLoading = true;
    try {
      markdownFiles = await listProjectMarkdown(selectedProjectId, selectedVaultId);
      if (!markdownFiles.some((item) => item.relativePath === selectedNotePath)) {
        selectedNotePath = '';
        noteContent = '';
      }
    } catch (cause) {
      error = messageOf(cause);
      markdownFiles = [];
    } finally {
      markdownLoading = false;
    }
  }

  async function openNote(file: MarkdownFile) {
    noteLoading = true;
    selectedNotePath = file.relativePath;
    noteContent = '';
    error = '';
    try {
      noteContent = await readProjectMarkdown(selectedProjectId, selectedVaultId, file.relativePath);
    } catch (cause) {
      error = messageOf(cause);
      selectedNotePath = '';
    } finally {
      noteLoading = false;
    }
  }

  function formatBytes(value: number) {
    if (value < 1024) return value + ' B';
    if (value < 1024 * 1024) return (value / 1024).toFixed(1) + ' KB';
    return (value / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function statusLabel(status: Vault['status']) {
    return ({ available: 'Available', missing: 'Missing', inaccessible: 'Inaccessible', needs_revalidation: 'Needs revalidation' })[status];
  }
</script>

<section class="content-page knowledge-page">
  <div class="page-heading-row">
    <div><div class="eyebrow"><span></span> LOCAL-FIRST CONTEXT</div><h1>Knowledge</h1><p>Register existing Markdown folders, grant each Project explicit access, and browse only the notes allowed by its saved scopes.</p></div>
    <button class="primary-action" disabled={!backendAvailable || busy} onclick={() => void chooseVaultFolder()}><Plus size={16} /> Register Vault</button>
  </div>

  {#if !backendAvailable}
    <div class="knowledge-empty"><strong>Desktop backend required</strong><p>Vault registration and local file access are available only in the desktop application.</p></div>
  {:else if loading}
    <div class="knowledge-empty">Loading local Projects and Vaults…</div>
  {:else}
    {#if error}<p class="knowledge-error" role="alert">{error}</p>{/if}
    {#if notice}<p class="knowledge-notice" role="status"><Check size={14} /> {notice}</p>{/if}

    {#if showRegisterForm}
      <div class="knowledge-panel register-panel">
        <div class="panel-heading"><div><span class="panel-kicker">REGISTER EXISTING DIRECTORY</span><h2>New Vault</h2></div><button class="icon-button" aria-label="Cancel registration" onclick={() => showRegisterForm = false}><X size={16} /></button></div>
        <label>Vault name<input bind:value={newVaultName} maxlength="120" placeholder="My knowledge base" /></label>
        <label>Selected folder<input value={newVaultPath} readonly /></label>
        <div class="knowledge-actions"><button class="subtle-button" onclick={() => showRegisterForm = false}>Cancel</button><button class="primary-action" disabled={busy || !newVaultName.trim()} onclick={() => void saveNewVault()}>{busy ? 'Registering…' : 'Register directory'}</button></div>
      </div>
    {/if}

    <div class="knowledge-section-heading"><div><span class="panel-kicker">LOCAL REGISTRY</span><h2>Vaults</h2><p>Registration stores directory metadata only. It does not import, move, or edit your notes.</p></div><button class="subtle-button" disabled={busy} onclick={() => void initialize()}><RefreshCw size={14} /> Refresh</button></div>
    {#if vaults.length === 0}
      <div class="knowledge-empty"><Folder size={22} /><strong>No Vaults registered</strong><p>Select an existing folder to connect a Markdown Vault.</p><button class="primary-action" onclick={() => void chooseVaultFolder()}><Plus size={15} /> Register first Vault</button></div>
    {:else}
      <div class="vault-grid">
        {#each vaults as vault (vault.id)}
          <article class:chosen={selectedVaultId === vault.id} class="vault-card">
            <div class="vault-card-top"><span class="vault-icon"><BookOpen size={17} /></span><span class:status-good={vault.status === 'available'} class:status-warn={vault.status !== 'available'} class="vault-status">{statusLabel(vault.status)}</span></div>
            <strong>{vault.name}</strong><small class="vault-path" title={vault.rootPath}>{vault.rootPath}</small>
            <div class="vault-card-actions"><button class="subtle-button" disabled={busy} onclick={() => void verifySelectedVault(vault.id)}>Verify</button><button class="subtle-button" disabled={busy} onclick={() => associations.some((item) => item.vaultId === vault.id) ? void selectAssociatedVault(vault.id) : attachVaultId = vault.id}>Use for Project</button><button class="icon-button danger-icon" aria-label={'Unregister ' + vault.name} disabled={busy} onclick={() => confirmUnregisterId = vault.id}><Trash2 size={14} /></button></div>
            {#if confirmUnregisterId === vault.id}<div class="inline-confirm"><span>Remove registry entry only?</span><button class="subtle-button" disabled={busy} onclick={() => confirmUnregisterId = ''}>Cancel</button><button class="subtle-button danger-text" disabled={busy} onclick={() => void removeSelectedVault(vault.id)}>Unregister</button></div>{/if}
          </article>
        {/each}
      </div>
    {/if}

    <div class="knowledge-section-heading access-heading"><div><span class="panel-kicker">PROJECT PERMISSIONS</span><h2>Project Vault access</h2><p>Every Project/Vault link has its own allowlist. An empty allowlist grants no note access.</p></div></div>
    <div class="knowledge-panel">
      {#if projects.length === 0}
        <div class="knowledge-empty"><strong>No active Projects</strong><p>Create or restore a Project before assigning Vault access.</p></div>
      {:else}
        <div class="knowledge-toolbar">
          <label class="knowledge-field">PROJECT<select value={selectedProjectId} onchange={(event) => { selectedProjectId = (event.currentTarget as HTMLSelectElement).value; void handleProjectChange(); }}>{#each projects as project}<option value={project.id}>{project.name}{project.archivedAt ? ' · Archived' : ''}</option>{/each}</select></label>
          <label class="knowledge-field">ADD VAULT<select bind:value={attachVaultId}><option value="">Choose registered Vault</option>{#each availableVaults as vault}<option value={vault.id}>{vault.name}</option>{/each}</select></label>
          <button class="primary-action" disabled={busy || !attachVaultId || !!selectedProject?.archivedAt} onclick={() => void attachVault()}><Plus size={14} /> Link Vault</button>
        </div>
        {#if associations.length === 0}
          <div class="knowledge-empty compact-empty"><strong>No Vaults linked to this Project</strong><p>Link a registered Vault, then explicitly select the folders or Markdown notes it may access.</p></div>
        {:else}
          <div class="association-tabs">
            {#each associations as association}
              {@const vault = vaults.find((item) => item.id === association.vaultId)}
              <button class:active={selectedVaultId === association.vaultId} class="association-tab" onclick={() => void selectAssociatedVault(association.vaultId)}><BookOpen size={14} /><span>{vault?.name ?? association.vaultId}</span><small>{association.scopes.length} scope{association.scopes.length === 1 ? '' : 's'}</small></button>
            {/each}
          </div>
          <div class="knowledge-search-panel">
            <div class="scope-heading"><div><span class="panel-kicker">LOCAL SEARCH</span><h3>Search Project knowledge</h3><p>Searches indexed notes across this Project's permitted Vault scopes.</p></div></div>
            <div class="knowledge-search-controls">
              <input aria-label="Search Project knowledge" bind:value={searchQuery} placeholder="Search notes, concepts, or phrases…" onkeydown={(event) => { if (event.key === 'Enter') void searchKnowledge(); }} />
              <button class="primary-action" disabled={searching || !searchQuery.trim() || !associations.some((item) => item.scopes.length > 0)} onclick={() => void searchKnowledge()}>{#if searching}<RefreshCw size={14} /> Searching…{:else}<Search size={14} /> Search{/if}</button>
            </div>
            {#if searchStaleEntries > 0}<p class="search-warning">{searchStaleEntries} indexed entries were skipped because their source or access could not be verified. Refresh the affected Vault indexes.</p>{/if}
            {#if searchResults.length > 0}
              <div class="knowledge-search-results">
                {#each searchResults as result (result.vaultId + ':' + result.relativePath)}
                  <article class="knowledge-search-result">
                    <div class="search-result-source"><strong>{result.relativePath}</strong><small>{result.vaultName} · {result.heading || 'Markdown note'} · Lines {result.startLine}–{result.endLine}</small></div>
                    <p>{result.excerpt}</p>
                    <button class="subtle-button" onclick={() => void openSearchResult(result)}>Open source note</button>
                  </article>
                {/each}
              </div>
            {:else if searchQuery.trim() && !searching}
              <p class="search-empty">No matching indexed excerpts. Confirm that the relevant Vault has been indexed and that the Project still has access to its source paths.</p>
            {/if}
          </div>
          {#if selectedAssociation && selectedVault}
            <div class="association-detail">
              <div class="association-detail-heading"><div><strong>{selectedVault.name}</strong><small>{selectedVault.rootPath}</small></div><button class="subtle-button danger-text" disabled={busy} onclick={() => confirmDetachId = selectedVaultId}>Detach from Project</button></div>
              {#if confirmDetachId === selectedVaultId}<div class="inline-confirm"><span>Remove this Project link? The Vault and its files remain.</span><button class="subtle-button" onclick={() => confirmDetachId = ''}>Cancel</button><button class="subtle-button danger-text" disabled={busy} onclick={() => void detachVault(selectedVaultId)}>Confirm detach</button></div>{/if}
              <div class="scope-layout">
                <div class="scope-picker">
                  <div class="scope-heading"><div><span class="panel-kicker">ALLOWLIST EDITOR</span><h3>Choose folders and notes</h3><p>Select a folder to include its Markdown files recursively, or select an individual note.</p></div><button class="subtle-button" disabled={treeLoading} onclick={() => void loadTree(treePath)}><RefreshCw size={13} /> Refresh</button></div>
                  <div class="tree-breadcrumb"><button onclick={() => void loadTree('.')}>Vault root</button>{#each treeSegments as segment, index}<ChevronRight size={12} /><button onclick={() => void loadTree(treeSegments.slice(0, index + 1).join('/'))}>{segment}</button>{/each}</div>
                  <label class="scope-root"><input type="checkbox" checked={draftScopes.includes('.')} disabled={!!selectedProject?.archivedAt} onchange={(event) => toggleScope('.', (event.currentTarget as HTMLInputElement).checked)} /><span><strong>Allow entire Vault</strong><small>Includes every Markdown note under this root.</small></span></label>
                  {#if treeLoading}<div class="tree-empty">Loading directory…</div>{:else if treeEntries.length === 0}<div class="tree-empty">No folders or Markdown notes in this directory.</div>{:else}
                    <div class="tree-list">
                      {#each treeEntries as entry (entry.relativePath)}
                        <div class="tree-entry">
                          <input type="checkbox" aria-label={'Allow ' + entry.relativePath} checked={scopeIsSelected(entry.relativePath)} disabled={scopeIsInherited(entry.relativePath) || !!selectedProject?.archivedAt} onchange={(event) => toggleScope(entry.relativePath, (event.currentTarget as HTMLInputElement).checked)} />
                          {#if entry.kind === 'directory'}
                            <Folder size={15} />
                            <button class="tree-entry-name" onclick={() => void loadTree(entry.relativePath)}>{entry.name}</button>
                            <button class="tree-open" aria-label={'Open ' + entry.name} onclick={() => void loadTree(entry.relativePath)}><ChevronRight size={14} /></button>
                          {:else}
                            <FileText size={15} /><span class="tree-entry-name">{entry.name}</span><small>{formatBytes(entry.size)}</small>
                          {/if}
                        </div>
                      {/each}
                    </div>
                  {/if}
                  <div class="scope-footer"><span>{draftScopes.length} selected scope{draftScopes.length === 1 ? '' : 's'}</span><button class="primary-action" disabled={busy || !!selectedProject?.archivedAt} onclick={() => void saveScopes()}>{busy ? 'Saving…' : 'Save access scopes'}</button></div>
                  {#if draftScopes.length > 0}<div class="scope-chips">{#each draftScopes as scope}<span>{scope === '.' ? 'Vault root (all notes)' : scope}</span>{/each}</div>{:else}<p class="scope-denied"><ShieldCheck size={14} /> No paths selected. This Project currently has no access to this Vault's notes.</p>{/if}
                </div>
                <div class="markdown-browser">
                  <div class="scope-heading"><div><span class="panel-kicker">SCOPED FILE BROWSER</span><h3>Permitted Markdown</h3><p>Only files inside the saved allowlist are listed.</p></div><button class="icon-button" aria-label="Refresh Markdown list" disabled={markdownLoading} onclick={() => void loadMarkdown()}><RefreshCw size={14} /></button></div>

                  <div class="index-toolbar">
                    <div>
                      {#if indexLoading}<small>Checking or refreshing local index…</small>
                      {:else if !scopesMatchSaved()}<small>Save your scope changes before indexing.</small>
                      {:else if indexStatus?.lastRefreshedAt}<small>{indexStatus.indexedFiles} indexed notes · {formatBytes(indexStatus.indexedBytes)} · Last refresh {new Date(indexStatus.lastRefreshedAt).toLocaleString()}</small>
                      {:else}<small>Not indexed yet. Indexing runs only when requested.</small>{/if}
                    </div>
                    <button class="subtle-button" disabled={busy || indexLoading || !selectedAssociation?.scopes.length || !scopesMatchSaved() || !!selectedProject?.archivedAt} onclick={() => void refreshIndex()}>{indexStatus?.lastRefreshedAt ? 'Refresh index' : 'Build index'}</button>
                  </div>
                  {#if indexStatus?.lastRefreshedAt && !indexLoading}
                    <p class="index-last-result">Last refresh: +{indexStatus.lastAdded} added · {indexStatus.lastUpdated} updated · {indexStatus.lastUnchanged} unchanged · {indexStatus.lastRemoved} removed</p>
                  {/if}
                  {#if markdownLoading}<div class="tree-empty">Loading permitted notes…</div>{:else if markdownFiles.length === 0}<div class="tree-empty"><FileText size={20} /><strong>No accessible notes</strong><span>Save one or more scopes to grant this Project read access.</span></div>{:else}
                    <div class="markdown-file-list">{#each markdownFiles as file (file.relativePath)}<button class:current={selectedNotePath === file.relativePath} class="markdown-file" onclick={() => void openNote(file)}><FileText size={14} /><span>{file.relativePath}</span><small>{formatBytes(file.size)}</small></button>{/each}</div>
                  {/if}
                  {#if selectedNotePath}<div class="note-viewer"><div class="note-viewer-heading"><strong>{selectedNotePath}</strong><span>READ ONLY</span></div>{#if noteLoading}<p>Reading note…</p>{:else}<pre>{noteContent}</pre>{/if}</div>{/if}
                </div>
              </div>
            </div>
          {/if}
        {/if}
      {/if}
    </div>

    <div class="knowledge-footnote"><ShieldCheck size={15} /><span>Indexing and search are manual, local, and limited to saved Project scopes. Search excerpts are untrusted reference text with source citations; they are not sent to an AI provider. The rebuildable index never modifies source Markdown files.</span></div>
  {/if}
</section>

<style>
  .knowledge-page { max-width: 1220px; }
  .knowledge-error { margin: 0 0 14px; padding: 10px 12px; border: 1px solid #704b42; border-radius: 8px; color: #f1b6a5; background: #2a1d1a; font-size: 11px; overflow-wrap: anywhere; }
  .knowledge-notice { display:flex; align-items:center; gap:7px; margin:0 0 14px; color:#b9d99a; font-size:10px; }
  .knowledge-section-heading { display:flex; align-items:flex-end; justify-content:space-between; gap:15px; margin:26px 0 12px; }
  .knowledge-section-heading h2 { margin:6px 0 4px; color:#e5eee5; font-size:17px; letter-spacing:-.4px; }
  .knowledge-section-heading p { margin:0; color:#849188; font-size:10px; line-height:1.55; }
  .knowledge-panel, .knowledge-empty, .vault-card { border:1px solid var(--line); border-radius:11px; background:#151d1b; }
  .knowledge-panel { padding:16px; }
  .knowledge-empty { display:flex; flex-direction:column; align-items:center; justify-content:center; gap:8px; min-height:145px; padding:22px; color:#87958b; text-align:center; }
  .knowledge-empty strong { color:#dce6dc; font-size:12px; }
  .knowledge-empty p { max-width:440px; margin:0; font-size:10px; line-height:1.6; }
  .knowledge-empty .primary-action { margin-top:7px; }
  .compact-empty { min-height:95px; border:0; background:transparent; }
  .vault-grid { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:10px; }
  .vault-card { min-width:0; padding:14px; background:#202020; }
  .vault-card.chosen { border-color:#6a8554; }
  .vault-card-top { display:flex; align-items:center; justify-content:space-between; margin-bottom:12px; }
  .vault-icon { display:grid; place-items:center; width:31px; height:31px; border-radius:8px; color:#c4e7a0; background:rgba(201,242,124,.09); }
  .vault-status { padding:4px 6px; border-radius:5px; font:8px var(--mono); }
  .status-good { color:#bde0a0; background:rgba(160,205,123,.10); }
  .status-warn { color:#e4bd8a; background:rgba(220,184,119,.10); }
  .vault-card > strong { display:block; color:#e2ebe2; font-size:12px; }
  .vault-path { display:block; overflow:hidden; margin-top:5px; color:#77857c; font-size:9px; text-overflow:ellipsis; white-space:nowrap; }
  .vault-card-actions { display:flex; align-items:center; gap:6px; margin-top:12px; }
  .vault-card-actions .subtle-button { height:27px; font-size:8px; }
  .vault-card-actions .icon-button { margin-left:auto; }
  .icon-button { display:grid; place-items:center; width:29px; height:29px; border:1px solid var(--line); border-radius:7px; color:#93a096; background:#111817; cursor:pointer; }
  .danger-icon { color:#c98d7e; }
  .danger-text { color:#d69b8e !important; }
  .inline-confirm { display:flex; align-items:center; flex-wrap:wrap; gap:7px; margin-top:10px; padding:9px; border:1px solid #59433b; border-radius:7px; color:#d8b3a8; background:#251d1a; font-size:9px; }
  .inline-confirm span { flex:1; min-width:130px; }
  .register-panel { display:grid; grid-template-columns:1fr 2fr; gap:10px; margin-bottom:15px; }
  .register-panel .panel-heading { display:flex; align-items:center; justify-content:space-between; grid-column:1/-1; }
  .panel-heading h2 { margin:5px 0; color:#e4ede3; font-size:15px; }
  .register-panel label { display:flex; flex-direction:column; gap:6px; color:#9aa69d; font-size:9px; }
  .register-panel input, .knowledge-field select { width:100%; min-width:0; padding:9px 10px; border:1px solid #35423a; border-radius:7px; outline:none; color:#dce6dc; background:#101715; font:10px system-ui; }
  .register-panel input:focus, .knowledge-field select:focus { border-color:#7c9a60; }
  .knowledge-actions { display:flex; justify-content:flex-end; gap:8px; grid-column:1/-1; }
  .access-heading { margin-top:34px; }
  .knowledge-toolbar { display:grid; grid-template-columns:1fr 1fr auto; align-items:end; gap:10px; }
  .knowledge-field { display:flex; flex-direction:column; gap:6px; color:#7f8d83; font:8px var(--mono); letter-spacing:.8px; }
  .knowledge-field select { height:36px; font:10px system-ui; letter-spacing:normal; }
  .association-tabs { display:flex; flex-wrap:wrap; gap:7px; margin-top:15px; padding-bottom:13px; border-bottom:1px solid var(--line-soft); }
  .association-tab { display:flex; align-items:center; gap:7px; min-height:32px; padding:0 10px; border:1px solid #303d35; border-radius:7px; color:#aab7ac; background:#101715; font-size:9px; cursor:pointer; }
  .association-tab.active { border-color:#77945c; color:#e0edd8; background:#1c2920; }
  .association-tab small { color:#819078; font-size:8px; }
  .association-detail { padding-top:14px; }
  .association-detail-heading { display:flex; align-items:center; justify-content:space-between; gap:10px; }
  .association-detail-heading > div { display:flex; flex-direction:column; gap:4px; min-width:0; }
  .association-detail-heading strong { color:#e1eae1; font-size:11px; }
  .association-detail-heading small { overflow:hidden; color:#78867d; font-size:9px; text-overflow:ellipsis; white-space:nowrap; }
  .scope-layout { display:grid; grid-template-columns:minmax(0,1.05fr) minmax(0,.95fr); gap:12px; margin-top:14px; }
  .scope-picker, .markdown-browser { min-width:0; padding:13px; border:1px solid #2e3b34; border-radius:9px; background:#101715; }
  .scope-heading { display:flex; align-items:flex-start; justify-content:space-between; gap:8px; }
  .scope-heading h3 { margin:5px 0 4px; color:#e0e9df; font-size:12px; }
  .scope-heading p { margin:0; color:#819087; font-size:9px; line-height:1.5; }
  .scope-heading .subtle-button { flex:0 0 auto; height:27px; font-size:8px; }
  .tree-breadcrumb { display:flex; align-items:center; flex-wrap:wrap; gap:4px; margin:13px 0 9px; color:#68766e; }
  .tree-breadcrumb button { padding:3px 2px; border:0; color:#b3c59e; background:transparent; font-size:9px; cursor:pointer; }
  .scope-root { display:flex; align-items:center; gap:9px; padding:9px; border:1px solid #42513e; border-radius:7px; background:rgba(201,242,124,.045); }
  .scope-root input, .tree-entry input { accent-color:#b8df8b; }
  .scope-root span { display:flex; flex-direction:column; gap:3px; }
  .scope-root strong { color:#d9e7d2; font-size:9px; }
  .scope-root small { color:#819087; font-size:8px; }
  .tree-list { max-height:230px; overflow:auto; margin-top:8px; }
  .tree-entry { display:flex; align-items:center; gap:8px; min-height:34px; padding:4px 6px; border-bottom:1px solid rgba(255,255,255,.035); color:#a6b4a8; }
  .tree-entry > :global(svg) { flex:0 0 auto; color:#9dbb83; }
  .tree-entry-name { flex:1; min-width:0; overflow:hidden; border:0; color:#cbd7ca; background:transparent; font-size:9px; text-align:left; text-overflow:ellipsis; white-space:nowrap; }
  button.tree-entry-name, .tree-open { cursor:pointer; }
  .tree-open { display:grid; place-items:center; width:24px; height:24px; border:0; color:#8c9b90; background:transparent; }
  .tree-entry > small { color:#718077; font-size:8px; }
  .tree-empty { display:flex; flex-direction:column; align-items:center; gap:6px; padding:22px 10px; color:#7c8a80; font-size:9px; text-align:center; }
  .tree-empty strong { color:#b9c6ba; font-size:10px; }
  .scope-footer { display:flex; align-items:center; justify-content:space-between; gap:10px; margin-top:11px; padding-top:10px; border-top:1px solid var(--line-soft); color:#849187; font-size:9px; }
  .scope-footer .primary-action { height:30px; font-size:9px; }
  .scope-chips { display:flex; flex-wrap:wrap; gap:5px; margin-top:9px; }
  .scope-chips span { padding:4px 6px; border:1px solid #354437; border-radius:5px; color:#b7c99f; background:#18221b; font:8px var(--mono); }
  .scope-denied { display:flex; align-items:center; gap:6px; margin:9px 0 0; color:#d4b78c; font-size:9px; }
  .knowledge-search-panel { margin-top:14px; padding:13px; border:1px solid #2e3b34; border-radius:9px; background:#101715; }
  .knowledge-search-controls { display:flex; gap:8px; margin-top:10px; }
  .knowledge-search-controls input { flex:1; min-width:0; height:34px; padding:0 10px; border:1px solid #35443a; border-radius:7px; outline:none; color:#dce6dc; background:#151e19; font:10px system-ui; }
  .knowledge-search-controls input:focus { border-color:#7c9a60; }
  .knowledge-search-controls .primary-action { flex:0 0 auto; height:34px; }
  .knowledge-search-results { display:grid; gap:8px; margin-top:12px; }
  .knowledge-search-result { padding:10px; border:1px solid #2d3b32; border-radius:7px; background:#151e19; }
  .search-result-source { display:flex; flex-direction:column; gap:4px; }
  .search-result-source strong { color:#dbe7d9; font-size:9px; overflow-wrap:anywhere; }
  .search-result-source small { color:#829188; font-size:8px; }
  .knowledge-search-result p { margin:8px 0; color:#b4c1b5; font:9px/1.6 ui-monospace,monospace; white-space:pre-wrap; overflow-wrap:anywhere; }
  .knowledge-search-result .subtle-button { height:26px; font-size:8px; }
  .search-warning, .search-empty { margin:9px 0 0; color:#d5b98e; font-size:8px; line-height:1.5; }
  .search-empty { color:#829188; }
  .index-toolbar { display:flex; align-items:center; justify-content:space-between; gap:8px; margin-top:10px; padding:8px; border:1px solid #2c3a31; border-radius:7px; background:#151e19; }
  .index-toolbar small { color:#91a092; font-size:8px; line-height:1.5; }
  .index-toolbar .subtle-button { flex:0 0 auto; height:28px; font-size:8px; }
  .index-last-result { margin:7px 0 0; color:#809080; font-size:8px; line-height:1.5; }
  .markdown-file-list { max-height:240px; overflow:auto; margin-top:10px; }
  .markdown-file { display:flex; align-items:center; gap:7px; width:100%; min-height:32px; padding:6px 7px; border:0; border-radius:5px; color:#b7c4b8; background:transparent; text-align:left; cursor:pointer; }
  .markdown-file:hover, .markdown-file.current { background:#202c24; color:#e0eadb; }
  .markdown-file :global(svg) { flex:0 0 auto; color:#9fbe82; }
  .markdown-file span { flex:1; min-width:0; overflow:hidden; font-size:9px; text-overflow:ellipsis; white-space:nowrap; }
  .markdown-file small { color:#718077; font-size:8px; }
  .note-viewer { margin-top:12px; border:1px solid #344239; border-radius:7px; overflow:hidden; }
  .note-viewer-heading { display:flex; justify-content:space-between; gap:8px; padding:8px 10px; border-bottom:1px solid var(--line-soft); color:#c9d7c9; font-size:9px; }
  .note-viewer-heading span { color:#a8c98c; font:8px var(--mono); }
  .note-viewer pre { max-height:300px; overflow:auto; margin:0; padding:12px; color:#c5d0c5; font:9px/1.6 ui-monospace,monospace; white-space:pre-wrap; overflow-wrap:anywhere; }
  .note-viewer p { padding:0 10px; color:#839187; font-size:9px; }
  .knowledge-footnote { display:flex; align-items:flex-start; gap:8px; margin-top:16px; color:#829087; font-size:9px; line-height:1.6; }
  .knowledge-footnote :global(svg) { flex:0 0 auto; color:#a6c18a; margin-top:1px; }
  @media (max-width: 900px) { .vault-grid { grid-template-columns:repeat(2,minmax(0,1fr)); } .scope-layout { grid-template-columns:1fr; } }
  @media (max-width: 650px) { .vault-grid, .knowledge-toolbar, .register-panel { grid-template-columns:1fr; } .register-panel .panel-heading, .knowledge-actions { grid-column:auto; } .page-heading-row { align-items:flex-start; flex-direction:column; } .association-detail-heading { align-items:flex-start; flex-direction:column; } }
</style>
