<script lang="ts">
  export let focusRunId = '';
  import { onMount } from 'svelte';
  import { Plus, Save, Play, RefreshCw, Trash2, X, ChevronDown, ChevronRight, ShieldCheck, Clock3, CheckCircle2, AlertCircle, PauseCircle, Bot, GitBranch, ArrowUp, ArrowDown, FileText, Sparkles } from '@lucide/svelte';
  import {
    listAgentProfiles, listSwarmDefinitions, saveSwarmDefinition, deleteSwarmDefinition, generateSwarmPlan,
    listSwarmRuns, startSwarmRun, continueSwarmRun, cancelSwarmRun, deleteSwarmRun, getTaskHistory,
    getSwarmPendingToolApproval, approveToolTask, rejectToolTask, getRunHistoryInfo, updateRunRetentionSettings,
    type AgentProfile, type SwarmDefinition, type SwarmTask, type SwarmRun, type PendingToolApproval, type TaskHistoryRecord, type SwarmPlanResult, type SwarmRunHistoryInfo, type SwarmRunRetentionSettings
  } from './backend';

  let profiles: AgentProfile[] = [];
  let definitions: SwarmDefinition[] = [];
  let runs: SwarmRun[] = [];
  let historyInfo: SwarmRunHistoryInfo = { storedRuns:0, limit:100, warningThreshold:80, criticalThreshold:90, warningLevel:'', retention:{ enabled:false, keepRecent:50 } };
  let retentionDraft: SwarmRunRetentionSettings = { enabled:false, keepRecent:50 };
  let retentionSaving = false;
  let selectedDefinitionId = '';
  let selectedRunId = '';
  let draft: SwarmDefinition = emptyDefinition();
  let editing = false;
  let loading = true;
  let saving = false;
  let runningAction = '';
  let error = '';
  let notice = '';
  let pendingApproval: PendingToolApproval | null = null;
  let pendingApprovalTaskId = '';
  let taskDetails: Record<string, TaskHistoryRecord> = {};
  let taskDetailOpenId = '';
  let expandedRunId = '';
  let showEditor = false;
  let showPlanner = false;
  let planningGoal = '';
  let planningMemberIds: string[] = [];
  let planningCoordinatorId = '';
  let planningBusy = false;
  let planningResult: SwarmPlanResult | null = null;
  let planningError = '';
  let polling: ReturnType<typeof setInterval> | undefined;

  function emptyDefinition(): SwarmDefinition {
    return { id: '', name: '', description: '', memberIds: [], tasks: [] };
  }

  function makeId(prefix: string): string {
    return prefix + '-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 7);
  }

  $: selectedDefinition = definitions.find((item) => item.id === selectedDefinitionId) ?? null;
  $: selectedRun = runs.find((item) => item.id === selectedRunId) ?? null;
  $: if (focusRunId && runs.some((run) => run.id === focusRunId) && (selectedRunId !== focusRunId || expandedRunId !== focusRunId)) {
    selectedRunId = focusRunId;
    expandedRunId = focusRunId;
    void refreshApproval();
  }
  $: eligibleProfiles = profiles.filter((profile) => draft.memberIds.includes(profile.id));
  $: planningCoordinators = profiles.filter((profile) => planningMemberIds.includes(profile.id) && !!profile.providerId?.trim() && !!profile.modelId?.trim());
  $: selectedPlanningCoordinator = profiles.find((profile) => profile.id === planningCoordinatorId) ?? null;

  onMount(() => {
    void refreshAll();
    polling = setInterval(() => {
      if (runs.some((run) => run.status === 'running' || run.status === 'approval_required')) void refreshRuns();
    }, 1800);
    return () => { if (polling) clearInterval(polling); };
  });

  async function refreshAll() {
    loading = true;
    error = '';
    try {
      const [agents, saved, history, capacity] = await Promise.all([listAgentProfiles(), listSwarmDefinitions(), listSwarmRuns(100), getRunHistoryInfo()]);
      profiles = agents;
      definitions = saved;
      runs = history;
      historyInfo = capacity;
      retentionDraft = { ...capacity.retention };
      if (!selectedDefinitionId || !saved.some((item) => item.id === selectedDefinitionId)) selectedDefinitionId = saved[0]?.id ?? '';
      if (!selectedRunId || !history.some((item) => item.id === selectedRunId)) selectedRunId = history[0]?.id ?? '';
      await refreshApproval();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not load swarm workspace.';
    } finally {
      loading = false;
    }
  }

  async function refreshRuns() {
    try {
      const [history, capacity] = await Promise.all([listSwarmRuns(100), getRunHistoryInfo()]);
      runs = history;
      historyInfo = capacity;
      if (selectedRunId && runs.some((run) => run.id === selectedRunId)) await refreshApproval();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not refresh swarm runs.';
    }
  }

  async function refreshApproval() {
    const run = runs.find((item) => item.id === selectedRunId);
    const node = run?.nodes.find((item) => item.taskId === run.currentNodeId);
    if (!run || run.status !== 'approval_required' || !node?.childTaskId) {
      pendingApproval = null;
      pendingApprovalTaskId = '';
      return;
    }
    try {
      const result = await getSwarmPendingToolApproval(run.id);
      pendingApproval = result.pending ? (result.approval ?? null) : null;
      pendingApprovalTaskId = result.pending ? node.childTaskId : '';
    } catch {
      pendingApproval = null;
      pendingApprovalTaskId = '';
    }
  }

  function openPlanner() {
    planningGoal = '';
    planningMemberIds = [];
    planningCoordinatorId = '';
    planningResult = null;
    planningError = '';
    planningBusy = false;
    showPlanner = true;
  }

  function togglePlanningMember(agentId: string, checked: boolean) {
    planningResult = null;
    planningError = '';
    if (checked && planningMemberIds.length < 6) {
      planningMemberIds = [...planningMemberIds, agentId];
    } else {
      planningMemberIds = planningMemberIds.filter((id) => id !== agentId);
    }
    if (!planningMemberIds.includes(planningCoordinatorId)) {
      const nextCoordinator = profiles.find((profile) =>
        planningMemberIds.includes(profile.id) && !!profile.providerId?.trim() && !!profile.modelId?.trim()
      );
      planningCoordinatorId = nextCoordinator?.id ?? '';
    }
  }

  async function requestGeneratedPlan(consent = false) {
    if (!planningGoal.trim() || planningMemberIds.length === 0 || !planningCoordinatorId || planningBusy) return;
    planningBusy = true;
    planningError = '';
    planningResult = null;
    try {
      const result = await generateSwarmPlan(
        planningGoal.trim(),
        [...planningMemberIds],
        planningCoordinatorId,
        consent
      );
      planningResult = result;
      if (result.status === 'approval_required') return;
      if (result.status !== 'generated' || !result.plan) {
        planningError = result.message || 'The coordinator could not generate a valid plan.';
        return;
      }
      draft = {
        id: makeId('swarm'),
        name: result.plan.name,
        description: result.plan.description || planningGoal.trim(),
        memberIds: [...planningMemberIds],
        tasks: result.plan.tasks.map((task) => ({ ...task, dependsOn: [...(task.dependsOn ?? [])], contextFrom: [...(task.contextFrom ?? [])] }))
      };
      editing = false;
      showPlanner = false;
      showEditor = true;
      notice = 'AI plan generated. Review and edit every task before saving.';
    } catch (cause) {
      planningError = cause instanceof Error ? cause.message : 'Could not generate a swarm plan.';
    } finally {
      planningBusy = false;
    }
  }

  function startNewDefinition() {
    draft = { ...emptyDefinition(), id: makeId('swarm'), tasks: [{ id: makeId('task'), title: 'First task', agentId: '', prompt: '', dependsOn: [], contextFrom: [] }] };
    editing = false;
    showEditor = true;
    error = '';
  }

  function editDefinition(definition: SwarmDefinition) {
    draft = JSON.parse(JSON.stringify(definition)) as SwarmDefinition;
    editing = true;
    showEditor = true;
    error = '';
  }

  function toggleMember(agentId: string, checked: boolean) {
    draft.memberIds = checked
      ? [...draft.memberIds, agentId].slice(0, 6)
      : draft.memberIds.filter((id) => id !== agentId);
    draft.tasks = draft.tasks.map((task) => ({ ...task, agentId: draft.memberIds.includes(task.agentId) ? task.agentId : (draft.memberIds[0] ?? '') }));
  }

  function addTask() {
    if (draft.tasks.length >= 12) return;
    draft.tasks = [...draft.tasks, { id: makeId('task'), title: '', agentId: draft.memberIds[0] ?? '', prompt: '', dependsOn: [], contextFrom: [] }];
  }

  function removeTask(taskId: string) {
    draft.tasks = draft.tasks.filter((task) => task.id !== taskId)
      .map((task) => ({ ...task, dependsOn: task.dependsOn.filter((id) => id !== taskId), contextFrom: (task.contextFrom ?? []).filter((id) => id !== taskId) }));
  }

  function updateTask(taskId: string, patch: Partial<SwarmTask>) {
    draft.tasks = draft.tasks.map((task) => task.id === taskId ? { ...task, ...patch } : task);
  }

  function toggleDependency(task: SwarmTask, dependencyId: string, checked: boolean) {
    updateTask(task.id, {
      dependsOn: checked ? [...task.dependsOn, dependencyId] : task.dependsOn.filter((id) => id !== dependencyId),
      contextFrom: checked ? (task.contextFrom ?? []).filter((id) => id !== dependencyId) : task.contextFrom
    });
  }

  function toggleContextSource(task: SwarmTask, sourceId: string, checked: boolean) {
    updateTask(task.id, {
      contextFrom: checked
        ? [...(task.contextFrom ?? []), sourceId]
        : (task.contextFrom ?? []).filter((id) => id !== sourceId)
    });
  }

  async function saveDefinition() {
    saving = true;
    error = '';
    try {
      const saved = await saveSwarmDefinition(draft);
      definitions = await listSwarmDefinitions();
      selectedDefinitionId = saved.id;
      showEditor = false;
      notice = 'Swarm team saved.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not save this swarm.';
    } finally {
      saving = false;
    }
  }

  async function removeDefinition(definition: SwarmDefinition) {
    if (!window.confirm('Delete this saved swarm definition? Existing run history will remain.')) return;
    runningAction = 'delete';
    error = '';
    try {
      await deleteSwarmDefinition(definition.id);
      definitions = await listSwarmDefinitions();
      selectedDefinitionId = definitions[0]?.id ?? '';
      if (draft.id === definition.id) showEditor = false;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not delete this swarm.';
    } finally {
      runningAction = '';
    }
  }

  async function launchRun(definition: SwarmDefinition) {
    runningAction = 'start';
    error = '';
    try {
      const run = await startSwarmRun(definition.id);
      selectedRunId = run.id;
      expandedRunId = run.id;
      await refreshRuns();
      notice = 'Swarm run started. Independent tasks may run in parallel, with a global limit of two active tasks.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not start this swarm.';
    } finally {
      runningAction = '';
    }
  }

  async function cancelRun(run: SwarmRun) {
    runningAction = run.id;
    try {
      await cancelSwarmRun(run.id);
      await refreshRuns();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not cancel this run.';
    } finally {
      runningAction = '';
    }
  }

  function isTerminalRun(status: string): boolean {
    return ['completed', 'failed', 'blocked', 'cancelled', 'interrupted'].includes(status);
  }

  async function saveRetention() {
    const keepRecent = Number(retentionDraft.keepRecent);
    if (!Number.isInteger(keepRecent) || keepRecent < 1 || keepRecent > 100) {
      error = 'Choose a retention count between 1 and 100.';
      return;
    }
    retentionSaving = true;
    error = '';
    try {
      const saved = await updateRunRetentionSettings({
        enabled: retentionDraft.enabled,
        keepRecent
      });
      retentionDraft = { ...saved };
      historyInfo = await getRunHistoryInfo();
      notice = saved.enabled
        ? `Automatic cleanup enabled. Up to ${saved.keepRecent} recent terminal runs will be retained when history reaches capacity.`
        : 'Automatic cleanup disabled. Run records will require manual deletion at capacity.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not save run retention settings.';
    } finally {
      retentionSaving = false;
    }
  }

  async function removeRun(run: SwarmRun) {
    if (!isTerminalRun(run.status) || runningAction) return;
    const confirmed = window.confirm(`Delete the "${run.definitionName}" run record? Its child agent task history will remain available.`);
    if (!confirmed) return;
    runningAction = run.id;
    error = '';
    try {
      await deleteSwarmRun(run.id);
      if (selectedRunId === run.id) {
        selectedRunId = '';
        pendingApproval = null;
        pendingApprovalTaskId = '';
      }
      if (expandedRunId === run.id) expandedRunId = '';
      await refreshRuns();
      notice = 'Swarm run record deleted. Child agent task history was preserved.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not delete this run record.';
    } finally {
      runningAction = '';
    }
  }

  async function continueProviderApproval(run: SwarmRun) {
    runningAction = run.id;
    error = '';
    try {
      await continueSwarmRun(run.id, true);
      await refreshRuns();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not resume this run.';
    } finally {
      runningAction = '';
    }
  }

  async function resolveToolApproval(approve: boolean) {
    if (!selectedRun || !pendingApprovalTaskId) return;
    runningAction = 'approval';
    error = '';
    try {
      if (approve) await approveToolTask(pendingApprovalTaskId);
      else await rejectToolTask(pendingApprovalTaskId);
      await continueSwarmRun(selectedRun.id, false);
      await refreshRuns();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not resolve the pending tool approval.';
    } finally {
      runningAction = '';
    }
  }

  function moveTask(taskId: string, direction: -1 | 1) {
    const index = draft.tasks.findIndex((task) => task.id === taskId);
    const next = index + direction;
    if (index < 0 || next < 0 || next >= draft.tasks.length) return;
    const reordered = [...draft.tasks];
    [reordered[index], reordered[next]] = [reordered[next], reordered[index]];
    draft.tasks = reordered;
  }

  async function toggleTaskDetails(taskId: string) {
    if (taskDetailOpenId === taskId) {
      taskDetailOpenId = '';
      return;
    }
    taskDetailOpenId = taskId;
    try {
      const record = await getTaskHistory(taskId);
      taskDetails = { ...taskDetails, [taskId]: record };
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not load child task history.';
    }
  }

  function statusLabel(status: string): string {
    return status.replaceAll('_', ' ');
  }

  function statusIcon(status: string) {
    if (status === 'completed') return CheckCircle2;
    if (status === 'running') return RefreshCw;
    if (status === 'approval_required') return ShieldCheck;
    if (status === 'failed' || status === 'blocked') return AlertCircle;
    if (status === 'cancelled' || status === 'interrupted') return PauseCircle;
    return Clock3;
  }

  function profileName(agentId: string): string {
    return profiles.find((profile) => profile.id === agentId)?.name ?? 'Missing agent profile';
  }
</script>

<section class="swarm-workspace">
  <div class="swarm-page-heading">
    <div><span class="swarm-eyebrow">COLLABORATIVE EXECUTION</span><h1>Swarm workspace</h1><p>Build reusable teams from saved agents, define task dependencies, and monitor bounded parallel runs.</p></div>
    <div class="swarm-heading-actions">
      <button class="swarm-button secondary" disabled={loading || profiles.length === 0} onclick={openPlanner}><Sparkles size={15}/> Generate with AI</button>
      <button class="swarm-button secondary" disabled={loading} onclick={() => void refreshAll()}><RefreshCw size={15}/> Refresh</button>
      <button class="swarm-button primary" disabled={loading || profiles.length === 0} onclick={startNewDefinition}><Plus size={16}/> New swarm</button>
    </div>
  </div>

  {#if error}<div class="swarm-alert" role="alert"><AlertCircle size={16}/>{error}</div>{/if}
  {#if notice}<div class="swarm-notice" role="status">{notice}</div>{/if}
  {#if !loading && historyInfo.warningLevel}
    <div class:critical={historyInfo.warningLevel === 'critical'} class="swarm-capacity-warning" role="status">
      <AlertCircle size={16}/>
      <span><strong>{historyInfo.warningLevel === 'critical' ? 'Run history is almost full.' : 'Run history is approaching its limit.'}</strong>
      {historyInfo.storedRuns} of {historyInfo.limit} records stored. {historyInfo.retention.enabled ? 'Automatic cleanup will run when capacity is reached.' : 'Automatic cleanup is off; enable it below or delete terminal records manually.'}</span>
    </div>
  {/if}
  {#if !loading}
    <section class="swarm-panel swarm-retention-panel">
      <div class="swarm-retention-copy"><span class="swarm-eyebrow">HISTORY MANAGEMENT</span><h2>Run retention</h2><p>Automatic cleanup is off by default. When enabled, it runs only when the 100-record store is full and removes the oldest terminal runs. Active and approval-waiting runs are never removed.</p><small>Capacity warnings appear at {historyInfo.warningThreshold} and {historyInfo.criticalThreshold} records.</small></div>
      <div class="swarm-retention-controls">
        <label><input type="checkbox" bind:checked={retentionDraft.enabled}/> Enable automatic cleanup</label>
        <label class="swarm-retention-count">Keep recent terminal runs <input type="number" min="1" max="100" bind:value={retentionDraft.keepRecent} disabled={!retentionDraft.enabled}/></label>
        <button class="swarm-button primary" disabled={retentionSaving} onclick={() => void saveRetention()}>{retentionSaving ? 'Saving…' : 'Save retention settings'}</button>
      </div>
    </section>
  {/if}
  {#if loading}
    <div class="swarm-empty"><RefreshCw size={20}/><strong>Loading local swarm data…</strong></div>
  {:else}
    {#if profiles.length === 0}
      <div class="swarm-empty"><Bot size={24}/><strong>No saved agent profiles</strong><p>Existing run history remains available below. Create an agent profile in Agents before building or running swarms.</p></div>
    {/if}
    <div class="swarm-overview">
      <article><span>SAVED TEAMS</span><strong>{definitions.length}</strong><small>Reusable definitions</small></article>
      <article><span>RUN HISTORY</span><strong>{historyInfo.storedRuns}/{historyInfo.limit}</strong><small>Stored run records</small></article>
      <article><span>ACTIVE / WAITING</span><strong>{runs.filter((run) => run.status === 'running' || run.status === 'approval_required').length}</strong><small>Live backend states</small></article>
    </div>



    <div class="swarm-layout">
      <section class="swarm-panel swarm-teams">
        <header><div><span class="swarm-eyebrow">TEAM LIBRARY</span><h2>Saved swarms</h2></div><button class="swarm-icon-button" title="Create swarm" disabled={profiles.length === 0} onclick={startNewDefinition}><Plus size={17}/></button></header>
        {#if definitions.length === 0}
          <div class="swarm-list-empty">No saved teams yet. Create a team and assign task nodes to its members.</div>
        {:else}
          {#each definitions as definition}
            <button class:chosen={selectedDefinitionId === definition.id} class="swarm-team-item" onclick={() => selectedDefinitionId = definition.id}>
              <span class="swarm-team-icon"><GitBranch size={17}/></span><span class="swarm-team-copy"><strong>{definition.name}</strong><small>{definition.memberIds.length} agents · {definition.tasks.length} tasks</small></span><ChevronRight size={15}/>
            </button>
          {/each}
        {/if}
        {#if selectedDefinition}
          <div class="swarm-team-actions">
            <button class="swarm-button secondary" onclick={() => editDefinition(selectedDefinition)}><Save size={14}/> Edit</button>
            <button class="swarm-button primary" disabled={runningAction !== '' || profiles.length === 0} onclick={() => void launchRun(selectedDefinition)}><Play size={14}/> Run team</button>
            <button class="swarm-icon-button danger" title="Delete swarm" disabled={runningAction !== ''} onclick={() => void removeDefinition(selectedDefinition)}><Trash2 size={15}/></button>
          </div>
        {/if}
      </section>

      <section class="swarm-panel swarm-runs">
        <header><div><span class="swarm-eyebrow">EXECUTION HISTORY</span><h2>Run monitor</h2></div><span class="swarm-live-indicator">Backend state</span></header>
        {#if runs.length === 0}
          <div class="swarm-list-empty">No runs yet. Select a saved team and start a run to see real task states here.</div>
        {:else}
          <div class="swarm-run-list">
            {#each runs as run}
              {@const Icon = statusIcon(run.status)}
              <article class:expanded={expandedRunId === run.id} class="swarm-run-card">
                <button class="swarm-run-summary" onclick={() => { selectedRunId = run.id; expandedRunId = expandedRunId === run.id ? '' : run.id; void refreshApproval(); }}>
                  <span class="swarm-run-status {run.status}"><Icon size={16}/></span>
                  <span class="swarm-run-copy"><strong>{run.definitionName}</strong><small>{new Date(run.createdAt).toLocaleString()} · {run.nodes.filter((node) => node.status === 'completed').length}/{run.nodes.length} tasks complete</small></span>
                  <span class="swarm-status-label {run.status}">{statusLabel(run.status)}</span>
                  {#if expandedRunId === run.id}<ChevronDown size={15}/>{:else}<ChevronRight size={15}/>{/if}
                </button>
                {#if isTerminalRun(run.status)}
                  <div class="swarm-run-actions"><button class="swarm-button danger" disabled={runningAction !== ''} onclick={() => void removeRun(run)}><Trash2 size={13}/> Delete run record</button></div>
                {/if}
                {#if expandedRunId === run.id}
                  <div class="swarm-run-details">
                    {#each run.definition.tasks as task}
                      {@const node = run.nodes.find((item) => item.taskId === task.id)}
                      {@const childTaskId = node?.childTaskId ?? ''}
                      {@const NodeIcon = statusIcon(node?.status ?? 'pending')}
                      <div class="swarm-task-row">
                        <span class="swarm-task-status {node?.status ?? 'pending'}"><NodeIcon size={14}/></span>
                        <span><strong>{task.title}</strong><small>{profileName(task.agentId)}{task.dependsOn.length ? ' · depends on ' + task.dependsOn.join(', ') : ''}{task.contextFrom?.length ? ' · context from ' + task.contextFrom.join(', ') : ''}</small></span>
                        <em>{statusLabel(node?.status ?? 'pending')}</em>
                      </div>
                      {#if childTaskId}
                        <button class="swarm-history-toggle" onclick={() => void toggleTaskDetails(childTaskId)}><FileText size={13}/>{taskDetailOpenId === childTaskId ? 'Hide child task history' : 'Inspect child task history'}</button>
                        {#if taskDetailOpenId === childTaskId && taskDetails[childTaskId]}
                          <div class="swarm-child-history">
                            <div><span>{taskDetails[childTaskId].providerId || 'Auto route'} / {taskDetails[childTaskId].modelId || 'Selected model'}</span><span>{taskDetails[childTaskId].inputTokens} input · {taskDetails[childTaskId].outputTokens} output tokens</span></div>
                            <strong>Task prompt</strong><pre>{taskDetails[childTaskId].task}</pre>
                            <strong>Output</strong><pre>{taskDetails[childTaskId].output || taskDetails[childTaskId].partialOutput || taskDetails[childTaskId].message || 'No output recorded.'}</pre>
                            {#if taskDetails[childTaskId].events?.length}
                              <strong>Task lifecycle</strong>
                              <div class="swarm-history-events">
                                {#each taskDetails[childTaskId].events.slice().reverse() as event}
                                  <div class="swarm-history-event">
                                    <span class="swarm-history-event-status">{statusLabel(event.status)}</span>
                                    <time>{new Date(event.occurredAt).toLocaleString()}</time>
                                    <p>{event.message}</p>
                                  </div>
                                {/each}
                              </div>
                            {/if}
                            {#if taskDetails[childTaskId].toolExecutions?.length}
                              <strong>Tool execution trace</strong>
                              {#each taskDetails[childTaskId].toolExecutions as tool}<div class="swarm-history-tool"><span>{tool.toolId}</span><em>{tool.status}</em>{#if tool.durationMillis !== undefined}<small>{tool.durationMillis} ms</small>{/if}</div>{/each}
                            {/if}
                          </div>
                        {/if}
                      {/if}
                      {#if node?.message}<p class="swarm-task-message">{node.message}</p>{/if}
                    {/each}
                    {#if run.message}<p class="swarm-run-message">{run.message}</p>{/if}
                    {#if run.status === 'approval_required' && selectedRunId === run.id}
                      {#if pendingApproval}
                        <div class="swarm-approval-card">
                          <span class="swarm-eyebrow">TOOL APPROVAL REQUIRED</span>
                          <strong>{pendingApproval.toolName} · {pendingApproval.toolId}</strong>
                          <p>{pendingApproval.description}</p>
                          <small>Exact arguments requested</small><pre>{pendingApproval.arguments}</pre>
                          <div class="swarm-approval-actions"><button class="swarm-button primary" disabled={runningAction !== ''} onclick={() => void resolveToolApproval(true)}>Approve tool &amp; resume</button><button class="swarm-button secondary" disabled={runningAction !== ''} onclick={() => void resolveToolApproval(false)}>Reject tool call</button></div>
                        </div>
                      {:else}
                        <div class="swarm-approval-card">
                          <span class="swarm-eyebrow">PROVIDER CONSENT REQUIRED</span>
                          <p>This child task is waiting for explicit approval to use its selected provider and model. No alternate model will be selected by this approval action.</p>
                          <button class="swarm-button primary" disabled={runningAction !== ''} onclick={() => void continueProviderApproval(run)}>Approve provider &amp; resume</button>
                        </div>
                      {/if}
                    {/if}
                    {#if run.status === 'running' || run.status === 'approval_required'}
                      <button class="swarm-button danger" disabled={runningAction !== ''} onclick={() => void cancelRun(run)}><X size={14}/> Cancel run</button>
                    {/if}
                  </div>
                {/if}
              </article>
            {/each}
          </div>
        {/if}
      </section>
    </div>

    {#if selectedDefinition}
      <section class="swarm-panel swarm-definition-preview">
        <header><div><span class="swarm-eyebrow">TEAM OVERVIEW</span><h2>{selectedDefinition.name}</h2><p>{selectedDefinition.description || 'No description provided.'}</p></div><span class="swarm-live-indicator">{selectedDefinition.memberIds.length} / 6 agents · {selectedDefinition.tasks.length} / 12 tasks</span></header>
        <div class="swarm-member-chips">{#each selectedDefinition.memberIds as id}<span><Bot size={13}/>{profileName(id)}</span>{/each}</div>
        <div class="swarm-preview-tasks">{#each selectedDefinition.tasks as task, index}<article><span>{String(index + 1).padStart(2, '0')}</span><div><strong>{task.title}</strong><small>{profileName(task.agentId)}{task.dependsOn.length ? ' · After ' + task.dependsOn.join(', ') : ' · No dependencies'}{task.contextFrom?.length ? ' · Shared context: ' + task.contextFrom.join(', ') : ''}</small></div></article>{/each}</div>
        <p class="swarm-boundary-note"><ShieldCheck size={15}/> Tasks use a maximum of two concurrent workers. Each child uses its saved agent profile and existing provider, tool-permission, usage, and approval policies. Direct dependency outputs and explicitly selected read-only context are passed as untrusted reference data.</p>
      </section>
    {/if}
  {/if}

  {#if showPlanner}
    <div class="swarm-modal-backdrop" role="presentation" onclick={(event) => { if (event.target === event.currentTarget && !planningBusy) showPlanner = false; }}>
      <dialog open class="swarm-editor-modal swarm-planner-modal" aria-modal="true" aria-labelledby="swarm-planner-title">
        <header>
          <div><span class="swarm-eyebrow">COORDINATOR PLANNING</span><h2 id="swarm-planner-title">Generate a task graph</h2><p>Describe the outcome. The coordinator will propose tasks for the agents you select.</p></div>
          <button class="swarm-icon-button" title="Close planner" aria-label="Close planner" disabled={planningBusy} onclick={() => showPlanner = false}><X size={17}/></button>
        </header>
        <div class="swarm-editor-body">
          <label class="swarm-field"><span>GOAL / DESIRED OUTCOME</span><textarea bind:value={planningGoal} oninput={() => { planningResult = null; planningError = ''; }} rows="4" maxlength="8192" placeholder="Example: Research a game concept, define its core loop, and prepare a concise development plan."></textarea></label>
          <div class="swarm-field">
            <span>TEAM MEMBERS · SELECT 1–6 SAVED AGENTS</span>
            <div class="swarm-agent-picker">
              {#each profiles as profile}
                <label>
                  <input type="checkbox" checked={planningMemberIds.includes(profile.id)} disabled={planningBusy || (!planningMemberIds.includes(profile.id) && planningMemberIds.length >= 6)} onchange={(event) => togglePlanningMember(profile.id, event.currentTarget.checked)}/>
                  <span><strong>{profile.name}</strong><small>{profile.description || profile.id}</small></span>
                </label>
              {/each}
            </div>
          </div>
          <label class="swarm-field">
            <span>COORDINATOR AGENT</span>
            <select bind:value={planningCoordinatorId} onchange={() => { planningResult = null; planningError = ''; }} disabled={planningBusy || planningCoordinators.length === 0}>
              <option value="">Select a configured coordinator</option>
              {#each planningCoordinators as profile}
                <option value={profile.id}>{profile.name} · {profile.providerId}/{profile.modelId}</option>
              {/each}
            </select>
            {#if planningMemberIds.length > 0 && planningCoordinators.length === 0}
              <small class="swarm-planner-help">None of the selected agents has both a provider and model configured. Configure one in Agents, then select it as coordinator.</small>
            {/if}
          </label>
          <p class="swarm-boundary-note"><ShieldCheck size={15}/> The selected coordinator receives your goal and team roster through its configured provider/model. Planning may consume quota or incur charges. Existing pricing, usage, and provider-consent policies still apply.</p>
          {#if planningResult?.status === 'approval_required'}
            <div class="swarm-planner-consent">
              <span class="swarm-eyebrow">PROVIDER CONSENT REQUIRED</span>
              <strong>{planningResult.providerId || selectedPlanningCoordinator?.providerId} / {planningResult.modelId || selectedPlanningCoordinator?.modelId}</strong>
              <p>{planningResult.message || 'The provider requires explicit approval before the coordinator can generate a plan.'}</p>
              <button class="swarm-button primary" disabled={planningBusy} onclick={() => void requestGeneratedPlan(true)}>{planningBusy ? 'Requesting…' : 'Approve provider use & generate plan'}</button>
            </div>
          {:else if planningResult?.status === 'generated'}
            <div class="swarm-notice">{planningResult.message}</div>
          {/if}
          {#if planningError}<div class="swarm-alert" role="alert">{planningError}</div>{/if}
        </div>
        <footer>
          <button class="swarm-button secondary" disabled={planningBusy} onclick={() => showPlanner = false}>Cancel</button>
          {#if planningResult?.status !== 'approval_required'}
            <button class="swarm-button primary" disabled={planningBusy || !planningGoal.trim() || planningMemberIds.length === 0 || !planningCoordinatorId} onclick={() => void requestGeneratedPlan(false)}>{planningBusy ? 'Generating…' : 'Generate task plan'}</button>
          {/if}
        </footer>
      </dialog>
    </div>
  {/if}

  {#if showEditor}
    <div class="swarm-modal-backdrop" role="presentation" onclick={(event) => { if (event.target === event.currentTarget) showEditor = false; }}>
      <dialog open class="swarm-editor-modal" aria-modal="true" aria-labelledby="swarm-editor-title">
        <header><div><span class="swarm-eyebrow">MANUAL TEAM BUILDER</span><h2 id="swarm-editor-title">{editing ? 'Edit swarm' : 'Create swarm'}</h2><p>Choose saved agents, then define explicit tasks and dependencies.</p></div><button class="swarm-icon-button" title="Close editor" onclick={() => showEditor = false}><X size={17}/></button></header>
        <div class="swarm-editor-body">
          <label class="swarm-field"><span>TEAM NAME</span><input bind:value={draft.name} maxlength="120" placeholder="e.g. Product delivery team"/></label>
          <label class="swarm-field"><span>DESCRIPTION</span><textarea bind:value={draft.description} rows="2" maxlength="2048" placeholder="What is this team intended to accomplish?"></textarea></label>
          <div class="swarm-field"><span>TEAM MEMBERS · SELECT 1–6 SAVED AGENTS</span>
            <div class="swarm-agent-picker">
              {#each profiles as profile}
                <label><input type="checkbox" checked={draft.memberIds.includes(profile.id)} disabled={!draft.memberIds.includes(profile.id) && draft.memberIds.length >= 6} onchange={(event) => toggleMember(profile.id, event.currentTarget.checked)}/><span><strong>{profile.name}</strong><small>{profile.description || profile.id}</small></span></label>
              {/each}
            </div>
          </div>
          <div class="swarm-task-editor-heading"><div><span class="swarm-eyebrow">TASK GRAPH</span><h3>Task nodes</h3></div><button class="swarm-button secondary" disabled={draft.tasks.length >= 12 || draft.memberIds.length === 0} onclick={addTask}><Plus size={14}/> Add task</button></div>
          {#if draft.memberIds.length === 0}<p class="swarm-inline-warning">Select at least one team member before assigning tasks.</p>{/if}
          {#each draft.tasks as task, index}
            <article class="swarm-task-editor">
              <header><strong>Task {index + 1}</strong><div class="swarm-task-editor-actions"><button class="swarm-icon-button" title="Move task up" aria-label="Move task up" disabled={index === 0} onclick={() => moveTask(task.id, -1)}><ArrowUp size={13}/></button><button class="swarm-icon-button" title="Move task down" aria-label="Move task down" disabled={index === draft.tasks.length - 1} onclick={() => moveTask(task.id, 1)}><ArrowDown size={13}/></button><button class="swarm-icon-button danger" title="Remove task" disabled={draft.tasks.length <= 1} onclick={() => removeTask(task.id)}><Trash2 size={14}/></button></div></header>
              <label class="swarm-field"><span>TASK TITLE</span><input value={task.title} maxlength="160" placeholder="Short task name" oninput={(event) => updateTask(task.id, { title: event.currentTarget.value })}/></label>
              <label class="swarm-field"><span>ASSIGNED AGENT</span><select value={task.agentId} onchange={(event) => updateTask(task.id, { agentId: event.currentTarget.value })}><option value="">Select a team member</option>{#each eligibleProfiles as profile}<option value={profile.id}>{profile.name}</option>{/each}</select></label>
              <label class="swarm-field"><span>INSTRUCTIONS / TASK PROMPT</span><textarea rows="3" value={task.prompt} maxlength="32768" placeholder="Describe the work this agent should perform." oninput={(event) => updateTask(task.id, { prompt: event.currentTarget.value })}></textarea></label>
              <div class="swarm-field"><span>DEPENDS ON</span><div class="swarm-dependency-picker">
                {#each draft.tasks.filter((candidate) => candidate.id !== task.id) as candidate}
                  <label><input type="checkbox" checked={task.dependsOn.includes(candidate.id)} onchange={(event) => toggleDependency(task, candidate.id, event.currentTarget.checked)}/>{candidate.title || 'Untitled task'}</label>
                {/each}
                {#if draft.tasks.length === 1}<small>No other tasks to depend on yet.</small>{/if}
              </div><small>Required prerequisites. This task waits for each selected task to complete.</small></div>
              <div class="swarm-field"><span>SHARE CONTEXT FROM</span><div class="swarm-dependency-picker">
                {#each draft.tasks.filter((candidate) => candidate.id !== task.id && !task.dependsOn.includes(candidate.id)) as candidate}
                  <label><input type="checkbox" checked={(task.contextFrom ?? []).includes(candidate.id)} onchange={(event) => toggleContextSource(task, candidate.id, event.currentTarget.checked)}/>{candidate.title || 'Untitled task'}</label>
                {/each}
                {#if draft.tasks.length === 1}<small>No other tasks available to share context.</small>{/if}
              </div><small>Optional read-only outputs. The source must finish first; this is a context-only prerequisite, not a Depends on relationship.</small></div>
            </article>
          {/each}
          <p class="swarm-boundary-note"><ShieldCheck size={15}/> Dependencies and shared-context sources must form an acyclic execution graph. Shared context is read-only, size-limited, and never transfers permissions. The backend validates team membership, task IDs, source references, and size limits before saving.</p>
          {#if error}<div class="swarm-alert" role="alert">{error}</div>{/if}
        </div>
        <footer><button class="swarm-button secondary" onclick={() => showEditor = false}>Discard</button><button class="swarm-button primary" disabled={saving || !draft.name.trim() || draft.memberIds.length === 0 || draft.tasks.length === 0 || draft.tasks.some((task) => !task.agentId || !task.title.trim() || !task.prompt.trim())} onclick={() => void saveDefinition()}>{saving ? 'Saving…' : 'Save swarm'}</button></footer>
      </dialog>
    </div>
  {/if}
</section>

<style>
  .swarm-workspace{display:flex;flex-direction:column;gap:16px;color:var(--text,#e8eee9);min-width:0}
  .swarm-page-heading{display:flex;justify-content:space-between;align-items:flex-end;gap:18px}
  .swarm-page-heading h1{font-size:27px;letter-spacing:-.8px;margin:7px 0 5px}
  .swarm-page-heading p,.swarm-panel header p{margin:0;color:var(--muted,#87948b);font-size:12px;line-height:1.5}
  .swarm-eyebrow{font:9px var(--mono,monospace);letter-spacing:1px;color:#9bbd8b}
  .swarm-heading-actions,.swarm-team-actions,.swarm-approval-actions{display:flex;gap:8px;align-items:center;flex-wrap:wrap}
  .swarm-button,.swarm-icon-button{display:inline-flex;align-items:center;justify-content:center;gap:7px;border:1px solid var(--line,#303b35);border-radius:8px;padding:9px 12px;background:#17201c;color:#dce6dd;font-size:11px;cursor:pointer}
  .swarm-button.primary{background:#a6c98c;color:#142016;border-color:#a6c98c;font-weight:700}
  .swarm-button.secondary{background:#171f1b}
  .swarm-button.danger,.swarm-icon-button.danger{color:#e8a19a;border-color:#68413d}
  .swarm-button:disabled,.swarm-icon-button:disabled{opacity:.45;cursor:not-allowed}
  .swarm-icon-button{padding:8px}
  .swarm-alert,.swarm-notice{display:flex;align-items:center;gap:8px;padding:11px 13px;border:1px solid #75433f;border-radius:8px;background:#2a1c1b;color:#efb0a8;font-size:11px}
  .swarm-notice{border-color:#405a3b;background:#1b261b;color:#b7d7a6}
  .swarm-empty,.swarm-list-empty{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:9px;padding:32px 18px;border:1px dashed var(--line,#303b35);border-radius:10px;color:var(--muted,#87948b);text-align:center;font-size:12px}
  .swarm-empty strong{color:#dce6dd}.swarm-empty p{margin:0}
  .swarm-capacity-warning{display:flex;align-items:flex-start;gap:9px;padding:11px 13px;border:1px solid #80653b;border-radius:8px;background:#2a2418;color:#e6c88f;font-size:10px;line-height:1.5}.swarm-capacity-warning strong{display:block;color:#f0d7a6}.swarm-capacity-warning.critical{border-color:#75433f;background:#2a1c1b;color:#efb0a8}.swarm-capacity-warning.critical strong{color:#f2c0b9}
  .swarm-overview{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px}
  .swarm-overview article,.swarm-panel{border:1px solid var(--line,#303b35);border-radius:10px;background:#111916}
  .swarm-overview article{display:flex;flex-direction:column;gap:5px;padding:13px 15px}
  .swarm-overview span,.swarm-panel header .swarm-eyebrow{font:8px var(--mono,monospace);letter-spacing:.8px;color:#839188}
  .swarm-overview strong{font-size:22px;color:#e4eee5}.swarm-overview small{font-size:9px;color:#7e8b82}
  .swarm-retention-panel{display:flex;justify-content:space-between;align-items:center;gap:20px;padding:14px 15px}.swarm-retention-copy{display:flex;flex-direction:column;gap:5px;max-width:650px}.swarm-retention-copy h2{margin:0;font-size:14px}.swarm-retention-copy p{margin:0;color:#9aa79d;font-size:10px;line-height:1.5}.swarm-retention-copy small{color:#839188;font-size:9px}.swarm-retention-controls{display:flex;align-items:center;gap:12px;flex-wrap:wrap;justify-content:flex-end}.swarm-retention-controls>label:first-child{display:flex;align-items:center;gap:6px;color:#c4d0c5;font-size:10px;white-space:nowrap}.swarm-retention-controls input[type=checkbox]{accent-color:#a6c98c}.swarm-retention-count{display:flex;align-items:center;gap:7px;color:#9aa79d;font-size:9px;white-space:nowrap}.swarm-retention-count input{width:62px;padding:7px;border:1px solid #344239;border-radius:6px;background:#0d1411;color:#e2ebe3}.swarm-retention-count input:disabled{opacity:.45}.swarm-run-actions{display:flex;justify-content:flex-end;padding:0 12px 8px}.swarm-run-actions .swarm-button{padding:6px 9px;font-size:9px}
  .swarm-layout{display:grid;grid-template-columns:minmax(245px,.78fr) minmax(0,1.65fr);gap:12px;align-items:start}
  .swarm-panel{min-width:0;overflow:hidden}
  .swarm-panel>header,.swarm-editor-modal>header{display:flex;justify-content:space-between;align-items:center;gap:12px;padding:15px;border-bottom:1px solid var(--line,#303b35)}
  .swarm-panel header h2,.swarm-editor-modal header h2{margin:4px 0 0;font-size:16px;color:#e2ebe3}
  .swarm-live-indicator{font:8px var(--mono,monospace);color:#9dbb8d;border:1px solid #40533c;padding:5px 7px;border-radius:20px;white-space:nowrap}
  .swarm-team-item{width:100%;display:flex;align-items:center;gap:9px;padding:12px;border:0;border-bottom:1px solid #202a24;background:transparent;color:inherit;text-align:left;cursor:pointer}
  .swarm-team-item.chosen{background:#1c2820}
  .swarm-team-icon{display:grid;place-items:center;width:31px;height:31px;border:1px solid #40523b;border-radius:8px;color:#a9ca8f}
  .swarm-team-copy{display:flex;flex:1;min-width:0;flex-direction:column;gap:4px}.swarm-team-copy strong{font-size:11px}.swarm-team-copy small{font-size:9px;color:#87948b}
  .swarm-team-actions{padding:11px;border-top:1px solid #202a24}.swarm-team-actions .swarm-button{flex:1}
  .swarm-run-list{display:flex;flex-direction:column}
  .swarm-run-card{border-bottom:1px solid #202a24}.swarm-run-summary{display:flex;align-items:center;gap:10px;width:100%;padding:12px;border:0;background:transparent;color:inherit;text-align:left;cursor:pointer}
  .swarm-run-status,.swarm-task-status{display:grid;place-items:center;width:30px;height:30px;flex:none;border-radius:8px;background:#252d28;color:#a4b0a7}
  .swarm-run-status.completed,.swarm-task-status.completed{color:#b5d79d;background:#243321}.swarm-run-status.running,.swarm-task-status.running{color:#9bc7e5;background:#1d2b35}.swarm-run-status.approval_required,.swarm-task-status.approval_required{color:#e3c18a;background:#352d1f}.swarm-run-status.failed,.swarm-run-status.blocked,.swarm-task-status.failed,.swarm-task-status.blocked{color:#e7a39b;background:#382321}
  .swarm-run-copy{display:flex;flex:1;min-width:0;flex-direction:column;gap:4px}.swarm-run-copy strong{font-size:11px}.swarm-run-copy small{font-size:9px;color:#849188}
  .swarm-status-label{font:8px var(--mono,monospace);text-transform:uppercase;color:#98a49b}.swarm-status-label.running{color:#9bc7e5}.swarm-status-label.approval_required{color:#e3c18a}.swarm-status-label.completed{color:#b5d79d}.swarm-status-label.failed,.swarm-status-label.blocked{color:#e7a39b}
  .swarm-run-details{padding:0 13px 14px 52px}.swarm-task-row{display:flex;align-items:center;gap:9px;padding:8px 0}.swarm-task-status{width:24px;height:24px}.swarm-task-row>span:nth-child(2){display:flex;flex:1;min-width:0;flex-direction:column;gap:3px}.swarm-task-row strong{font-size:10px}.swarm-task-row small,.swarm-task-row em{font-size:8px;color:#89968d}.swarm-task-row em{font-style:normal;text-transform:uppercase}
  .swarm-history-toggle{display:inline-flex;align-items:center;gap:6px;margin:0 0 6px 33px;padding:5px 7px;border:1px solid #344239;border-radius:6px;background:#151d19;color:#a9c59c;font-size:9px;cursor:pointer}
  .swarm-child-history{display:flex;flex-direction:column;gap:7px;margin:4px 0 10px 33px;padding:10px;border:1px solid #344239;border-radius:8px;background:#0e1511}
  .swarm-child-history>div:first-child{display:flex;justify-content:space-between;gap:10px;color:#8e9b91;font-size:8px}
  .swarm-child-history>strong{font-size:9px;color:#c8d6c8}
  .swarm-child-history pre{max-height:220px;overflow:auto;margin:0;padding:8px;border-radius:6px;background:#080d0a;color:#cbd8ce;font-size:9px;line-height:1.5;white-space:pre-wrap;overflow-wrap:anywhere}
  .swarm-history-tool{display:flex;gap:10px;align-items:center;padding:5px 0;border-top:1px solid #263229;font-size:9px;color:#b5c4b6}
  .swarm-history-events{display:flex;flex-direction:column;gap:0;margin:0 0 4px;padding-left:9px;border-left:1px solid #344239}
  .swarm-history-event{position:relative;display:grid;grid-template-columns:minmax(0,1fr) auto;gap:3px 8px;padding:7px 0 7px 10px;font-size:9px}
  .swarm-history-event:before{content:"";position:absolute;left:-13px;top:11px;width:6px;height:6px;border:1px solid #829a79;border-radius:50%;background:#172019}
  .swarm-history-event-status{color:#b5c4b6;text-transform:capitalize}
  .swarm-history-event time{color:#78867c;font-size:8px}
  .swarm-history-event p{grid-column:1/-1;margin:0;color:#89968d;line-height:1.45}
  .swarm-history-tool span{flex:1}.swarm-history-tool em{font-style:normal;color:#9fc18b}.swarm-history-tool small{color:#849188}
  .swarm-task-message,.swarm-run-message{margin:0 0 7px 33px;color:#e4b2a9;font-size:9px;line-height:1.5}
  .swarm-approval-card{margin:10px 0;padding:12px;border:1px solid #655238;border-radius:8px;background:#241f17;display:flex;flex-direction:column;gap:8px}.swarm-approval-card strong{font-size:11px}.swarm-approval-card p{margin:0;color:#c5bda9;font-size:10px;line-height:1.5}.swarm-approval-card small{font-size:9px;color:#bcae8f}.swarm-approval-card pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:180px;overflow:auto;margin:0;padding:9px;border-radius:6px;background:#14130f;color:#ded6c3;font-size:9px}
  .swarm-definition-preview header{align-items:flex-start}.swarm-definition-preview header p{margin-top:5px}.swarm-member-chips{display:flex;gap:7px;flex-wrap:wrap;padding:12px 15px}.swarm-member-chips span{display:flex;align-items:center;gap:5px;padding:6px 8px;border:1px solid #334139;border-radius:20px;color:#b6c9b5;font-size:9px}
  .swarm-preview-tasks{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;padding:0 15px 14px}.swarm-preview-tasks article{display:flex;align-items:center;gap:9px;padding:10px;border:1px solid #29352e;border-radius:8px;background:#151d19}.swarm-preview-tasks article>span{font:10px var(--mono,monospace);color:#9fc18b}.swarm-preview-tasks article div{display:flex;flex-direction:column;gap:4px;min-width:0}.swarm-preview-tasks strong{font-size:10px}.swarm-preview-tasks small{font-size:8px;color:#859188}
  .swarm-boundary-note{display:flex;gap:8px;align-items:flex-start;margin:0;padding:12px 15px;border-top:1px solid #29352e;color:#9eae9f;font-size:9px;line-height:1.5}.swarm-boundary-note :global(svg){flex:none;color:#9fc18b}
  .swarm-modal-backdrop{position:fixed;inset:0;z-index:1000;display:flex;align-items:center;justify-content:center;padding:20px;background:#050908bd}
  .swarm-editor-modal{position:relative;margin:0;padding:0;color:inherit;display:flex;flex-direction:column;width:min(760px,100%);max-height:min(92vh,900px);border:1px solid #3a4940;border-radius:12px;background:#111916;box-shadow:0 24px 80px #0009}
  .swarm-editor-modal>header p{margin:5px 0 0;color:#87948b;font-size:10px}.swarm-editor-body{overflow:auto;padding:15px;display:flex;flex-direction:column;gap:14px}.swarm-editor-modal>footer{display:flex;justify-content:flex-end;gap:8px;padding:13px 15px;border-top:1px solid #303b35}.swarm-planner-modal{width:min(680px,100%)}.swarm-planner-help{color:#e3c18a;font-size:9px;line-height:1.5}.swarm-planner-consent{display:flex;flex-direction:column;gap:8px;padding:12px;border:1px solid #655238;border-radius:8px;background:#241f17}.swarm-planner-consent strong{font-size:11px;color:#e8ddc7}.swarm-planner-consent p{margin:0;color:#c5bda9;font-size:10px;line-height:1.5}
  .swarm-field{display:flex;flex-direction:column;gap:6px;min-width:0}.swarm-field>span{font:8px var(--mono,monospace);letter-spacing:.7px;color:#8c9b90}.swarm-field input,.swarm-field textarea,.swarm-field select{width:100%;box-sizing:border-box;padding:9px 10px;border:1px solid #344239;border-radius:7px;background:#0d1411;color:#e2ebe3;font:inherit;font-size:11px;outline:none}.swarm-field input:focus,.swarm-field textarea:focus,.swarm-field select:focus{border-color:#91b77b;box-shadow:0 0 0 2px #91b77b24}.swarm-field textarea{resize:vertical;line-height:1.5}
  .swarm-agent-picker{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:7px}.swarm-agent-picker label{display:flex;align-items:center;gap:8px;padding:9px;border:1px solid #2e3b33;border-radius:7px;background:#151d19;min-width:0}.swarm-agent-picker label span{display:flex;flex-direction:column;gap:3px;min-width:0}.swarm-agent-picker strong{font-size:10px}.swarm-agent-picker small{font-size:8px;color:#89968d;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.swarm-agent-picker input,.swarm-dependency-picker input{accent-color:#a6c98c}
  .swarm-task-editor-heading{display:flex;align-items:center;justify-content:space-between}.swarm-task-editor-heading h3{margin:4px 0 0;font-size:14px}.swarm-task-editor{display:flex;flex-direction:column;gap:11px;padding:12px;border:1px solid #354239;border-radius:9px;background:#151d19}.swarm-task-editor>header{display:flex;justify-content:space-between;align-items:center}.swarm-task-editor>header strong{font-size:11px;color:#b9d1ad}
  .swarm-dependency-picker{display:flex;flex-wrap:wrap;gap:9px}.swarm-dependency-picker label{display:flex;align-items:center;gap:5px;color:#c0cbc1;font-size:9px}.swarm-dependency-picker small{color:#849188;font-size:9px}.swarm-inline-warning{margin:0;color:#e3c18a;font-size:10px}
  @media(max-width:900px){.swarm-layout{grid-template-columns:1fr}.swarm-overview{grid-template-columns:repeat(3,minmax(0,1fr))}}
  @media(max-width:620px){.swarm-retention-panel{align-items:flex-start;flex-direction:column}.swarm-retention-controls{justify-content:flex-start}.swarm-page-heading{align-items:flex-start;flex-direction:column}.swarm-overview{grid-template-columns:1fr}.swarm-preview-tasks,.swarm-agent-picker{grid-template-columns:1fr}.swarm-status-label{display:none}.swarm-run-details{padding-left:12px}.swarm-modal-backdrop{padding:8px}.swarm-editor-modal{max-height:96vh}}
</style>
