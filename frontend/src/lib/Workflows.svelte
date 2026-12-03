<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { listAgentProfiles, listWorkflows, saveWorkflow, deleteWorkflow, startWorkflowRun, listWorkflowRuns, cancelWorkflowRun, continueWorkflowRun, getWorkflowPendingToolApproval, approveWorkflowTool, rejectWorkflowTool, deleteWorkflowRun, listWorkflowSchedules, saveWorkflowSchedule, setWorkflowScheduleEnabled, deleteWorkflowSchedule, getWorkflowAutomationSettings, updateWorkflowAutomationSettings, type AgentProfile, type WorkflowDefinition, type WorkflowStep, type WorkflowRun, type WorkflowPendingToolApproval, type WorkflowSchedule, type WorkflowScheduleInput, type WorkflowAutomationSettings } from './backend';

  let workflows: WorkflowDefinition[] = [];
  let agents: AgentProfile[] = [];
  let loading = true;
  let busy = false;
  let error = '';
  let notice = '';
  let editingId = '';
  let pendingDeleteId = '';
  let runs: WorkflowRun[] = [];
  let pendingApprovals: Record<string, WorkflowPendingToolApproval> = {};
  let runError = '';
  let runBusyId = '';
  let pendingDeleteRunId = '';
  let pollTimer: number | undefined;
  let hasActiveRun = false;
  $: hasActiveRun = runs.some(run => run.status === 'running' || run.status === 'queued' || run.status === 'approval_required');
  let formOpen = false;
  let draft = { name: '', description: '' };
  let steps: WorkflowStep[] = [];
  let schedules: WorkflowSchedule[] = [];
  let runtimeMode: WorkflowAutomationSettings['runtimeMode'] = 'app_open';
  let scheduleError = '';
  let scheduleBusy = false;
  let scheduleFormOpen = false;
  let editingScheduleId = '';
  let pendingDeleteScheduleId = '';
  let schedulePollTimer: number | undefined;
  const weekdayOptions = [
    { value: 0, label: 'Sun' }, { value: 1, label: 'Mon' }, { value: 2, label: 'Tue' },
    { value: 3, label: 'Wed' }, { value: 4, label: 'Thu' }, { value: 5, label: 'Fri' }, { value: 6, label: 'Sat' }
  ];
  let scheduleDraft: WorkflowScheduleInput = {
    id: '', workflowId: '', enabled: true, frequency: 'daily', localTime: '09:00', weekdays: [], timeZone: 'UTC'
  };

  onMount(() => {
    void load();
    void loadRuns();
    void loadSchedules();
    void loadAutomationSettings();
    pollTimer = window.setInterval(() => void loadRuns(), 1800);
    schedulePollTimer = window.setInterval(() => void loadSchedules(), 15000);
  });
  onDestroy(() => {
    if (pollTimer !== undefined) window.clearInterval(pollTimer);
    if (schedulePollTimer !== undefined) window.clearInterval(schedulePollTimer);
  });

  async function load() {
    loading = true;
    error = '';
    try {
      const [saved, profiles] = await Promise.all([listWorkflows(), listAgentProfiles()]);
      workflows = saved;
      agents = profiles;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not load workflows.';
    } finally {
      loading = false;
    }
  }

  async function loadSchedules() {
    scheduleError = '';
    try {
      schedules = await listWorkflowSchedules();
    } catch (cause) {
      scheduleError = cause instanceof Error ? cause.message : 'Could not load workflow schedules.';
    }
  }

  async function loadAutomationSettings() {
    try {
      const settings = await getWorkflowAutomationSettings();
      runtimeMode = settings.runtimeMode;
    } catch (cause) {
      scheduleError = cause instanceof Error ? cause.message : 'Could not load workflow automation settings.';
    }
  }

  function localTimeZone() {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  }

  function openSchedule(item: WorkflowDefinition) {
    editingScheduleId = '';
    pendingDeleteScheduleId = '';
    scheduleDraft = {
      id: `schedule-${Date.now().toString(36)}`,
      workflowId: item.id,
      enabled: true,
      frequency: 'daily',
      localTime: '09:00',
      weekdays: [],
      timeZone: localTimeZone()
    };
    scheduleFormOpen = true;
    scheduleError = '';
  }

  function editSchedule(schedule: WorkflowSchedule) {
    editingScheduleId = schedule.id;
    pendingDeleteScheduleId = '';
    scheduleDraft = {
      id: schedule.id,
      workflowId: schedule.workflowId,
      enabled: schedule.enabled,
      frequency: schedule.frequency,
      localTime: schedule.localTime,
      weekdays: [...(schedule.weekdays ?? [])],
      timeZone: schedule.timeZone
    };
    scheduleFormOpen = true;
    scheduleError = '';
  }

  async function saveSchedule() {
    if (scheduleBusy) return;
    if (scheduleDraft.frequency === 'weekly' && scheduleDraft.weekdays.length === 0) {
      scheduleError = 'Choose at least one weekday for a weekly schedule.';
      return;
    }
    scheduleBusy = true;
    scheduleError = '';
    try {
      const input: WorkflowScheduleInput = {
        ...scheduleDraft,
        weekdays: scheduleDraft.frequency === 'weekly' ? [...scheduleDraft.weekdays] : []
      };
      const saved = await saveWorkflowSchedule(input);
      schedules = [...schedules.filter(item => item.id !== saved.id), saved].sort((a, b) => a.nextRunAt.localeCompare(b.nextRunAt));
      scheduleFormOpen = false;
      notice = editingScheduleId ? 'Schedule updated.' : 'Schedule created.';
      editingScheduleId = '';
    } catch (cause) {
      scheduleError = cause instanceof Error ? cause.message : 'Could not save workflow schedule.';
    } finally {
      scheduleBusy = false;
    }
  }

  async function toggleSchedule(schedule: WorkflowSchedule) {
    if (scheduleBusy) return;
    scheduleBusy = true;
    scheduleError = '';
    try {
      const updated = await setWorkflowScheduleEnabled(schedule.id, !schedule.enabled);
      schedules = schedules.map(item => item.id === updated.id ? updated : item);
    } catch (cause) {
      scheduleError = cause instanceof Error ? cause.message : 'Could not update workflow schedule.';
    } finally {
      scheduleBusy = false;
    }
  }

  async function removeSchedule(schedule: WorkflowSchedule) {
    if (scheduleBusy) return;
    if (pendingDeleteScheduleId !== schedule.id) {
      pendingDeleteScheduleId = schedule.id;
      return;
    }
    scheduleBusy = true;
    scheduleError = '';
    try {
      await deleteWorkflowSchedule(schedule.id);
      schedules = schedules.filter(item => item.id !== schedule.id);
      pendingDeleteScheduleId = '';
      notice = 'Schedule deleted.';
    } catch (cause) {
      scheduleError = cause instanceof Error ? cause.message : 'Could not delete workflow schedule.';
      pendingDeleteScheduleId = '';
    } finally {
      scheduleBusy = false;
    }
  }

  function formatScheduleNextRun(schedule: WorkflowSchedule) {
    try {
      return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', timeZone: schedule.timeZone }).format(new Date(schedule.nextRunAt));
    } catch {
      return formatRunTime(schedule.nextRunAt);
    }
  }

  function formatScheduleRecurrence(schedule: WorkflowSchedule) {
    if (schedule.frequency === 'daily') return 'Daily';
    return 'Weekly · ' + weekdayOptions.filter(day => (schedule.weekdays ?? []).includes(day.value)).map(day => day.label).join(', ');
  }

  async function saveRuntimeMode() {
    if (scheduleBusy) return;
    scheduleBusy = true;
    scheduleError = '';
    try {
      const saved = await updateWorkflowAutomationSettings({ runtimeMode });
      runtimeMode = saved.runtimeMode;
      notice = runtimeMode === 'background'
        ? 'Background mode enabled. Closing the window will keep Agent Hub running in the system tray.'
        : 'Agent Hub will exit when the main window closes.';
    } catch (cause) {
      scheduleError = cause instanceof Error ? cause.message : 'Could not update runtime mode.';
      await loadAutomationSettings();
    } finally {
      scheduleBusy = false;
    }
  }

  function makeStep(index: number): WorkflowStep {
    return { id: `step-${index + 1}`, title: `Step ${index + 1}`, agentId: agents[0]?.id ?? '', prompt: '' };
  }

  function createWorkflow() {
    editingId = '';
    draft = { name: '', description: '' };
    steps = [makeStep(0)];
    formOpen = true;
    notice = '';
  }

  function editWorkflow(item: WorkflowDefinition) {
    editingId = item.id;
    draft = { name: item.name, description: item.description ?? '' };
    steps = item.steps.map(step => ({ ...step }));
    formOpen = true;
    notice = '';
  }

  function addStep() {
    if (steps.length >= 10) return;
    steps = [...steps, makeStep(steps.length)];
  }

  function removeStep(index: number) {
    if (steps.length <= 1) return;
    steps = steps.filter((_, i) => i !== index).map((step, i) => ({ ...step, id: `step-${i + 1}` }));
  }

  function moveStep(index: number, direction: -1 | 1) {
    const target = index + direction;
    if (target < 0 || target >= steps.length) return;
    const next = [...steps];
    [next[index], next[target]] = [next[target], next[index]];
    steps = next.map((step, i) => ({ ...step, id: `step-${i + 1}` }));
  }

  async function save() {
    if (busy) return;
    busy = true;
    error = '';
    try {
      const definition: WorkflowDefinition = {
        id: editingId || `workflow-${Date.now().toString(36)}`,
        name: draft.name.trim(),
        description: draft.description.trim(),
        steps: steps.map((step, i) => ({ ...step, id: `step-${i + 1}`, title: step.title.trim(), agentId: step.agentId.trim(), prompt: step.prompt.trim() }))
      };
      const saved = await saveWorkflow(definition);
      workflows = [...workflows.filter(item => item.id !== saved.id), saved].sort((x, y) => x.name.localeCompare(y.name));
      formOpen = false;
      notice = 'Workflow saved.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not save workflow.';
    } finally {
      busy = false;
    }
  }


  async function loadRuns() {
    try {
      const savedRuns = await listWorkflowRuns(30);
      runs = savedRuns;
      const approvals = await Promise.all(savedRuns.filter(run => run.status === 'approval_required').map(async run => {
        try {
          return [run.id, await getWorkflowPendingToolApproval(run.id)] as const;
        } catch {
          return [run.id, { pending: false }] as const;
        }
      }));
      pendingApprovals = Object.fromEntries(approvals);
    } catch (cause) {
      runError = cause instanceof Error ? cause.message : 'Could not load workflow run history.';
    }
  }

  async function startRun(item: WorkflowDefinition) {
    if (runBusyId || hasActiveRun) return;
    runBusyId = item.id;
    runError = '';
    try {
      const run = await startWorkflowRun(item.id);
      runs = [run, ...runs.filter(value => value.id !== run.id)];
      notice = 'Started workflow: ' + item.name;
      await loadRuns();
    } catch (cause) {
      runError = cause instanceof Error ? cause.message : 'Could not start workflow.';
    } finally {
      runBusyId = '';
    }
  }

  async function cancelRun(run: WorkflowRun) {
    if (runBusyId) return;
    runBusyId = run.id;
    runError = '';
    try {
      await cancelWorkflowRun(run.id);
      await loadRuns();
    } catch (cause) {
      runError = cause instanceof Error ? cause.message : 'Could not cancel workflow.';
    } finally {
      runBusyId = '';
    }
  }

  async function continueRun(run: WorkflowRun) {
    if (runBusyId) return;
    runBusyId = run.id;
    runError = '';
    try {
      await continueWorkflowRun(run.id, true);
      await loadRuns();
    } catch (cause) {
      runError = cause instanceof Error ? cause.message : 'Could not continue workflow.';
    } finally {
      runBusyId = '';
    }
  }

  async function approveTool(run: WorkflowRun) {
    if (runBusyId) return;
    runBusyId = run.id;
    runError = '';
    try {
      await approveWorkflowTool(run.id);
      await loadRuns();
    } catch (cause) {
      runError = cause instanceof Error ? cause.message : 'Could not approve tool call.';
    } finally {
      runBusyId = '';
    }
  }

  async function rejectTool(run: WorkflowRun) {
    if (runBusyId) return;
    runBusyId = run.id;
    runError = '';
    try {
      await rejectWorkflowTool(run.id);
      await loadRuns();
    } catch (cause) {
      runError = cause instanceof Error ? cause.message : 'Could not reject tool call.';
    } finally {
      runBusyId = '';
    }
  }

  async function removeRun(run: WorkflowRun) {
    if (runBusyId) return;
    if (pendingDeleteRunId !== run.id) {
      pendingDeleteRunId = run.id;
      return;
    }
    runBusyId = run.id;
    runError = '';
    try {
      await deleteWorkflowRun(run.id);
      pendingDeleteRunId = '';
      await loadRuns();
    } catch (cause) {
      runError = cause instanceof Error ? cause.message : 'Could not delete workflow run.';
    } finally {
      runBusyId = '';
    }
  }

  function isTerminalRun(status: string) {
    return ['completed', 'failed', 'blocked', 'cancelled', 'interrupted'].includes(status);
  }

  function formatRunTime(value: string) {
    if (!value) return '—';
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString();
  }

  async function remove(item: WorkflowDefinition) {
    if (busy) return;
    pendingDeleteId = item.id;
  }

  async function confirmRemove(item: WorkflowDefinition) {
    if (busy || pendingDeleteId !== item.id) return;
    busy = true;
    error = '';
    try {
      await deleteWorkflow(item.id);
      workflows = workflows.filter(value => value.id !== item.id);
      pendingDeleteId = '';
      if (editingId === item.id) formOpen = false;
      notice = 'Workflow deleted.';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not delete workflow.';
      pendingDeleteId = '';
    } finally {
      busy = false;
    }
  }
</script>

<section class="content-page workflow-page">
  <div class="page-heading-row">
    <div>
      <div class="eyebrow"><span></span> WORKFLOW AUTOMATION</div>
      <h1>Workflows</h1>
      <p>Create repeatable, ordered sequences using your saved Agent profiles.</p>
    </div>
    <button class="primary-action" disabled={agents.length === 0 || busy} onclick={createWorkflow}>New workflow</button>
  </div>

  <div class="workflow-boundary">
    <strong>Execution boundary</strong>
    <span>Manual and scheduled runs use the same Agent Task runtime. Provider consent, budgets, tool permissions, and approvals still apply.</span>
  </div>

  <section class="workflow-runtime-card">
    <div>
      <span class="panel-kicker">SCHEDULED EXECUTION</span>
      <h2>When should schedules run?</h2>
      <p>Choose whether schedules stop when you close the main window or continue while Agent Hub stays in the system tray.</p>
    </div>
    <label class="workflow-field">
      <span>RUNTIME MODE</span>
      <select bind:value={runtimeMode} onchange={() => void saveRuntimeMode()} disabled={scheduleBusy}>
        <option value="app_open">While Agent Hub is open</option>
        <option value="background">Continue in background</option>
      </select>
    </label>
    <p class="workflow-runtime-note">
      {#if runtimeMode === 'background'}
        Closing the window hides Agent Hub to the system tray. The app must remain running; choosing Quit, signing out, or shutting down stops schedules.
      {:else}
        Closing the main window exits Agent Hub and stops the scheduler.
      {/if}
      Missed schedules are skipped. Provider and tool approvals are never granted automatically.
    </p>
  </section>

  {#if scheduleError}<p class="workflow-error" role="alert">{scheduleError}</p>{/if}

  {#if scheduleFormOpen}
    <section class="workflow-editor schedule-editor">
      <div class="workflow-editor-heading">
        <div><span class="panel-kicker">{editingScheduleId ? 'EDIT SCHEDULE' : 'NEW SCHEDULE'}</span><h2>{editingScheduleId ? 'Update schedule' : 'Schedule a workflow'}</h2></div>
        <button class="subtle-button" disabled={scheduleBusy} onclick={() => scheduleFormOpen = false}>Close</button>
      </div>
      <label class="workflow-field"><span>WORKFLOW</span>
        <select bind:value={scheduleDraft.workflowId} disabled={scheduleBusy}>
          {#each workflows as item}<option value={item.id}>{item.name}</option>{/each}
        </select>
      </label>
      <div class="workflow-schedule-fields">
        <label class="workflow-field"><span>REPEAT</span>
          <select bind:value={scheduleDraft.frequency} disabled={scheduleBusy}>
            <option value="daily">Daily</option>
            <option value="weekly">Weekly</option>
          </select>
        </label>
        <label class="workflow-field"><span>LOCAL TIME</span>
          <input type="time" bind:value={scheduleDraft.localTime} disabled={scheduleBusy} />
        </label>
      </div>
      {#if scheduleDraft.frequency === 'weekly'}
        <fieldset class="workflow-days" disabled={scheduleBusy}>
          <legend>RUN ON</legend>
          {#each weekdayOptions as day}
            <label><input type="checkbox" bind:group={scheduleDraft.weekdays} value={day.value} /> {day.label}</label>
          {/each}
        </fieldset>
      {/if}
      <p class="workflow-runtime-note">Time zone: {scheduleDraft.timeZone}. The schedule uses this local time zone and adjusts for daylight-saving changes.</p>
      <label class="workflow-schedule-enabled"><input type="checkbox" bind:checked={scheduleDraft.enabled} disabled={scheduleBusy} /> Enable this schedule</label>
      <div class="workflow-editor-actions">
        <button class="primary-action" disabled={scheduleBusy || (scheduleDraft.frequency === 'weekly' && scheduleDraft.weekdays.length === 0)} onclick={() => void saveSchedule()}>{scheduleBusy ? 'Saving…' : 'Save schedule'}</button>
        <button class="subtle-button" disabled={scheduleBusy} onclick={() => scheduleFormOpen = false}>Cancel</button>
      </div>
    </section>
  {/if}

  {#if notice}<p class="workflow-notice" role="status">{notice}</p>{/if}
  {#if error}<p class="workflow-error" role="alert">{error}</p>{/if}

  {#if formOpen}
    <div class="workflow-editor">
      <div class="workflow-editor-heading">
        <div><span class="panel-kicker">{editingId ? 'EDIT WORKFLOW' : 'NEW WORKFLOW'}</span><h2>{editingId ? 'Update workflow' : 'Build a workflow'}</h2></div>
        <button class="subtle-button" disabled={busy} onclick={() => formOpen = false}>Close</button>
      </div>
      <label class="workflow-field"><span>NAME</span><input bind:value={draft.name} maxlength="120" placeholder="e.g. Research and summarize" /></label>
      <label class="workflow-field"><span>DESCRIPTION</span><textarea bind:value={draft.description} maxlength="2048" rows="2" placeholder="What should this workflow accomplish?"></textarea></label>
      <div class="workflow-step-list">
        {#each steps as step, index}
          <article class="workflow-step">
            <div class="workflow-step-heading">
              <strong><span>{String(index + 1).padStart(2, '0')}</span> {step.title || `Step ${index + 1}`}</strong>
              <div>
                <button class="subtle-button" disabled={busy || index === 0} onclick={() => moveStep(index, -1)} aria-label="Move step up">↑</button>
                <button class="subtle-button" disabled={busy || index === steps.length - 1} onclick={() => moveStep(index, 1)} aria-label="Move step down">↓</button>
                <button class="subtle-button danger-action" disabled={busy || steps.length === 1} onclick={() => removeStep(index)}>Remove</button>
              </div>
            </div>
            <div class="workflow-step-fields">
              <label class="workflow-field"><span>STEP TITLE</span><input bind:value={step.title} maxlength="160" placeholder="Step title" /></label>
              <label class="workflow-field"><span>AGENT PROFILE</span>
                <select bind:value={step.agentId}>
                  <option value="">Select an agent</option>
                  {#each agents as agent}<option value={agent.id}>{agent.name}</option>{/each}
                </select>
              </label>
              <label class="workflow-field workflow-prompt"><span>INSTRUCTIONS</span><textarea bind:value={step.prompt} maxlength="16384" rows="4" placeholder="Describe what this agent should do. The previous step's output will be supplied as untrusted reference data."></textarea></label>
            </div>
          </article>
        {/each}
      </div>
      <div class="workflow-editor-actions">
        <button class="subtle-button" disabled={busy || steps.length >= 10} onclick={addStep}>Add step ({steps.length}/10)</button>
        <button class="primary-action" disabled={busy || !draft.name.trim() || steps.some(step => !step.title.trim() || !step.agentId || !step.prompt.trim())} onclick={() => void save()}>{busy ? 'Saving…' : 'Save workflow'}</button>
      </div>
    </div>
  {:else if loading}
    <div class="workflow-empty">Loading workflow definitions…</div>
  {:else if workflows.length === 0}
    <div class="workflow-empty">
      <strong>No workflows yet</strong>
      <p>Build a sequence from existing Agent profiles. Use Swarm for branching or parallel tasks.</p>
      <button class="primary-action" disabled={agents.length === 0} onclick={createWorkflow}>Create your first workflow</button>
      {#if agents.length === 0}<small>Create an Agent profile first to add workflow steps.</small>{/if}
    </div>
  {:else}
    <div class="workflow-list">
      {#each workflows as item}
        <article class="workflow-card">
          <div class="workflow-card-main">
            <div><strong>{item.name}</strong><p>{item.description || 'No description provided.'}</p></div>
            <span>{item.steps.length} {item.steps.length === 1 ? 'step' : 'steps'}</span>
          </div>
          <ol>
            {#each item.steps as step}
              <li><span>{step.title}</span><small>{agents.find(agent => agent.id === step.agentId)?.name ?? 'Missing Agent profile'}</small></li>
            {/each}
          </ol>
          <div class="workflow-card-actions">
            <button class="subtle-button" disabled={!!runBusyId || hasActiveRun} onclick={() => void startRun(item)}>{runBusyId === item.id ? 'Starting…' : 'Run'}</button>
            <button class="subtle-button" onclick={() => openSchedule(item)}>Schedule</button>
            <button class="subtle-button" onclick={() => editWorkflow(item)}>Edit</button>
            {#if pendingDeleteId === item.id}
              <span class="workflow-delete-confirm">Delete this workflow?</span>
              <button class="subtle-button danger-action" disabled={busy} onclick={() => void confirmRemove(item)}>Confirm</button>
              <button class="subtle-button" disabled={busy} onclick={() => pendingDeleteId = ''}>Cancel</button>
            {:else}
              <button class="subtle-button danger-action" disabled={busy} onclick={() => void remove(item)}>Delete</button>
            {/if}
          </div>
        </article>
      {/each}
    </div>
  {/if}

  <section class="workflow-schedules">
    <div class="workflow-runs-heading">
      <div><span class="panel-kicker">RECURRING AUTOMATION</span><h2>Schedules</h2></div>
      <button class="subtle-button" disabled={scheduleBusy} onclick={() => void loadSchedules()}>Refresh</button>
    </div>
    {#if schedules.length === 0}
      <div class="workflow-empty"><strong>No schedules yet</strong><p>Use Schedule on a workflow to create a daily or weekly trigger.</p></div>
    {:else}
      <div class="workflow-schedule-list">
        {#each schedules as schedule}
          <article class="workflow-schedule-card">
            <div class="workflow-schedule-main">
              <strong>{workflows.find(item => item.id === schedule.workflowId)?.name ?? schedule.workflowId}</strong>
              <span>{formatScheduleRecurrence(schedule)} at {schedule.localTime}</span>
              <small>{schedule.timeZone} · Next: {formatScheduleNextRun(schedule)}</small>
              {#if schedule.lastOutcome}<small>Last outcome: {schedule.lastOutcome.replaceAll('_', ' ')}</small>{/if}
              {#if schedule.lastMessage}<small>{schedule.lastMessage}</small>{/if}
            </div>
            <div class="workflow-schedule-actions">
              <span class:run-complete={schedule.enabled} class:run-warning={!schedule.enabled}>{schedule.enabled ? 'Enabled' : 'Paused'}</span>
              <button class="subtle-button" disabled={scheduleBusy} onclick={() => void toggleSchedule(schedule)}>{schedule.enabled ? 'Pause' : 'Resume'}</button>
              <button class="subtle-button" disabled={scheduleBusy} onclick={() => editSchedule(schedule)}>Edit</button>
              {#if pendingDeleteScheduleId === schedule.id}
                <button class="subtle-button danger-action" disabled={scheduleBusy} onclick={() => void removeSchedule(schedule)}>Confirm delete</button>
                <button class="subtle-button" disabled={scheduleBusy} onclick={() => pendingDeleteScheduleId = ''}>Cancel</button>
              {:else}
                <button class="subtle-button danger-action" disabled={scheduleBusy} onclick={() => void removeSchedule(schedule)}>Delete</button>
              {/if}
            </div>
          </article>
        {/each}
      </div>
    {/if}
  </section>

  <section class="workflow-runs">
    <div class="workflow-runs-heading">
      <div><span class="panel-kicker">EXECUTION HISTORY</span><h2>Recent runs</h2></div>
      <button class="subtle-button" disabled={!!runBusyId} onclick={() => void loadRuns()}>Refresh</button>
    </div>
    {#if runError}<p class="workflow-error" role="alert">{runError}</p>{/if}
    {#if runs.length === 0}
      <div class="workflow-empty workflow-run-empty"><strong>No workflow runs yet</strong><p>Runs appear here after you manually start or schedule a saved workflow.</p></div>
    {:else}
      <div class="workflow-run-list">
        {#each runs as run}
          <article class="workflow-run-card">
            <div class="workflow-run-heading">
              <div><strong>{run.workflowName}</strong><small>{formatRunTime(run.createdAt)}</small></div>
              <span class:run-active={run.status === 'running' || run.status === 'queued'} class:run-warning={run.status === 'approval_required'} class:run-failed={run.status === 'failed' || run.status === 'blocked'} class:run-complete={run.status === 'completed'}>{run.status.replaceAll('_', ' ')}</span>
            </div>
            {#if run.message}<p class="workflow-run-message">{run.message}</p>{/if}
            <ol class="workflow-run-steps">
              {#each run.steps as step, index}
                <li>
                  <span class="workflow-step-index">{String(index + 1).padStart(2, '0')}</span>
                  <span class="workflow-run-step-title">{step.title}<small>{agents.find(agent => agent.id === step.agentId)?.name ?? step.agentId}</small></span>
                  <span class="workflow-run-step-status">{step.status.replaceAll('_', ' ')}</span>
                </li>
              {/each}
            </ol>
            {#if run.status === 'approval_required'}
              {#if pendingApprovals[run.id]?.pending && pendingApprovals[run.id]?.approval}
                <div class="workflow-approval-panel">
                  <strong>Tool approval required</strong>
                  <p>{pendingApprovals[run.id]?.approval?.toolName} — {pendingApprovals[run.id]?.approval?.description}</p>
                  <pre>{pendingApprovals[run.id]?.approval?.arguments}</pre>
                  <div class="workflow-run-actions">
                    <button class="primary-action" disabled={!!runBusyId} onclick={() => void approveTool(run)}>Approve this tool call</button>
                    <button class="subtle-button danger-action" disabled={!!runBusyId} onclick={() => void rejectTool(run)}>Reject</button>
                  </div>
                </div>
              {:else}
                <div class="workflow-approval-panel">
                  <strong>Provider consent required</strong>
                  <p>Review the selected provider and model in the Agent Task details before continuing. Continuing explicitly approves this paused request; normal usage and budget policies still apply.</p>
                  <button class="primary-action" disabled={!!runBusyId} onclick={() => void continueRun(run)}>Approve provider request and continue</button>
                </div>
              {/if}
            {:else if run.status === 'running' || run.status === 'queued'}
              <div class="workflow-run-actions"><button class="subtle-button danger-action" disabled={!!runBusyId} onclick={() => void cancelRun(run)}>Cancel run</button></div>
            {/if}
            {#if isTerminalRun(run.status)}
              <div class="workflow-run-actions">
                {#if pendingDeleteRunId === run.id}
                  <span class="workflow-delete-confirm">Delete this run history?</span>
                  <button class="subtle-button danger-action" disabled={!!runBusyId} onclick={() => void removeRun(run)}>Confirm</button>
                  <button class="subtle-button" disabled={!!runBusyId} onclick={() => pendingDeleteRunId = ''}>Keep</button>
                {:else}
                  <button class="subtle-button danger-action" disabled={!!runBusyId} onclick={() => void removeRun(run)}>Delete history</button>
                {/if}
              </div>
            {/if}
          </article>
        {/each}
      </div>
    {/if}
  </section>
</section>

<style>
  .workflow-page { display:grid; gap:16px; }
  .workflow-runs { display:grid; gap:12px; margin-top:8px; }
  .workflow-runs-heading,.workflow-run-heading { display:flex; align-items:center; justify-content:space-between; gap:10px; }
  .workflow-runs-heading h2 { margin:4px 0 0; color:var(--text-primary); font-size:15px; }
  .workflow-run-list { display:grid; gap:10px; }
  .workflow-run-card { display:grid; gap:11px; min-width:0; padding:15px; border:1px solid var(--border-subtle); border-radius:11px; background:var(--surface); }
  .workflow-run-heading > div { display:grid; gap:4px; min-width:0; }
  .workflow-run-heading strong { color:var(--text-primary); font-size:12px; }
  .workflow-run-heading small,.workflow-run-message { color:var(--text-muted); font-size:10px; }
  .workflow-run-heading > span { flex:0 0 auto; padding:4px 7px; border:1px solid var(--border-subtle); border-radius:20px; color:var(--text-muted); font-size:9px; text-transform:capitalize; }
  .workflow-run-heading > span.run-active { color:#8fc6e7; border-color:rgba(90,160,205,.35); }
  .workflow-run-heading > span.run-warning { color:#d9b77b; border-color:rgba(190,150,75,.4); }
  .workflow-run-heading > span.run-failed { color:#e39a9a; border-color:rgba(190,90,90,.35); }
  .workflow-run-heading > span.run-complete { color:#9bc9a8; border-color:rgba(100,170,120,.35); }
  .workflow-run-message { margin:0; line-height:1.5; }
  .workflow-run-steps { display:grid; gap:8px; margin:0; padding:10px 0; border-top:1px solid var(--line-soft); border-bottom:1px solid var(--line-soft); list-style:none; }
  .workflow-run-steps li { display:grid; grid-template-columns:24px minmax(0,1fr) auto; align-items:center; gap:8px; }
  .workflow-step-index { color:var(--text-muted); font:10px var(--mono); }
  .workflow-run-step-title { display:grid; gap:3px; min-width:0; color:var(--text-secondary); font-size:10px; }
  .workflow-run-step-title small { color:var(--text-muted); font-size:9px; }
  .workflow-run-step-status { color:var(--text-muted); font-size:9px; text-transform:capitalize; }
  .workflow-approval-panel { display:grid; gap:8px; padding:12px; border:1px solid rgba(190,150,75,.35); border-radius:9px; background:var(--surface-raised); }
  .workflow-approval-panel strong { color:var(--text-primary); font-size:11px; }
  .workflow-approval-panel p { margin:0; color:var(--text-muted); font-size:10px; line-height:1.5; }
  .workflow-approval-panel pre { max-height:180px; overflow:auto; margin:0; padding:9px; border-radius:7px; color:var(--text-secondary); background:var(--surface); font:10px/1.5 var(--mono); white-space:pre-wrap; overflow-wrap:anywhere; }
  .workflow-run-actions { display:flex; justify-content:flex-end; align-items:center; gap:8px; flex-wrap:wrap; }
  .workflow-run-empty { min-height:110px; }
  .workflow-boundary { display:flex; flex-wrap:wrap; gap:8px 14px; align-items:center; padding:12px 14px; border:1px solid var(--border-subtle); border-radius:10px; background:var(--surface-raised); }
  .workflow-boundary strong { color:var(--text-primary); font-size:11px; }
  .workflow-boundary span,.workflow-empty p,.workflow-empty small { color:var(--text-muted); font-size:10px; line-height:1.5; }
  .workflow-notice,.workflow-error { margin:0; font-size:11px; }
  .workflow-notice { color:#a8d9bd; }
  .workflow-error { color:#e39a9a; }
  .workflow-list { display:grid; grid-template-columns:repeat(auto-fit,minmax(280px,1fr)); gap:12px; }
  .workflow-card,.workflow-editor,.workflow-empty { min-width:0; padding:17px; border:1px solid var(--border-subtle); border-radius:12px; background:var(--surface); }
  .workflow-card-main,.workflow-editor-heading,.workflow-step-heading,.workflow-editor-actions,.workflow-card-actions { display:flex; align-items:center; justify-content:space-between; gap:10px; }
  .workflow-card-main { align-items:flex-start; }
  .workflow-card-main strong,.workflow-empty strong { color:var(--text-primary); font-size:13px; }
  .workflow-card-main p { margin:5px 0 0; color:var(--text-muted); font-size:10px; line-height:1.5; }
  .workflow-card-main > span { flex:0 0 auto; color:var(--text-muted); font:10px var(--mono); }
  .workflow-card ol { display:grid; gap:8px; margin:14px 0; padding:12px 0; border-top:1px solid var(--line-soft); border-bottom:1px solid var(--line-soft); list-style:none; counter-reset:steps; }
  .workflow-card li { display:flex; justify-content:space-between; gap:8px; color:var(--text-secondary); font-size:10px; }
  .workflow-card li small { color:var(--text-muted); text-align:right; }
  .workflow-card-actions { justify-content:flex-end; flex-wrap:wrap; }
  .workflow-delete-confirm { color:var(--text-muted); font-size:10px; }
  .workflow-empty { display:grid; justify-items:center; gap:9px; min-height:190px; align-content:center; text-align:center; }
  .workflow-editor { display:grid; gap:14px; }
  .workflow-editor-heading h2 { margin:5px 0 0; color:var(--text-primary); font-size:16px; }
  .workflow-field { display:grid; gap:6px; min-width:0; }
  .workflow-field > span { color:var(--text-muted); font-size:9px; font-weight:700; letter-spacing:.09em; }
  .workflow-field input,.workflow-field select,.workflow-field textarea { width:100%; min-width:0; padding:9px 10px; border:1px solid var(--border-subtle); border-radius:7px; color:var(--text-primary); background:var(--surface-raised); font:inherit; font-size:11px; }
  .workflow-field textarea { resize:vertical; line-height:1.5; }
  .workflow-step-list { display:grid; gap:10px; }
  .workflow-step { display:grid; gap:12px; padding:13px; border:1px solid var(--border-subtle); border-radius:10px; background:var(--surface-raised); }
  .workflow-step-heading strong { color:var(--text-primary); font-size:11px; }
  .workflow-step-heading strong span { color:var(--text-muted); font:10px var(--mono); }
  .workflow-step-heading > div { display:flex; gap:5px; }
  .workflow-step-fields { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px; }
  .workflow-prompt { grid-column:1/-1; }
  .workflow-editor-actions { justify-content:space-between; flex-wrap:wrap; }
  @media(max-width:700px) { .workflow-step-fields { grid-template-columns:1fr; } .workflow-prompt { grid-column:auto; } .workflow-step-heading { align-items:flex-start; } }

  .workflow-runtime-card { display:grid; grid-template-columns:minmax(0,1fr) minmax(220px,300px); gap:10px 18px; align-items:center; padding:16px; border:1px solid var(--border-subtle); border-radius:12px; background:var(--surface); }
  .workflow-runtime-card h2 { margin:5px 0; color:var(--text-primary); font-size:15px; }
  .workflow-runtime-card p { margin:0; color:var(--text-muted); font-size:11px; line-height:1.5; }
  .workflow-runtime-card .workflow-field { margin:0; }
  .workflow-runtime-note { grid-column:1/-1; color:var(--text-muted); font-size:10px; line-height:1.5; }
  .workflow-schedules { display:grid; gap:12px; margin-top:8px; }
  .workflow-schedule-list { display:grid; gap:10px; }
  .workflow-schedule-card { display:flex; justify-content:space-between; align-items:center; gap:14px; min-width:0; padding:14px; border:1px solid var(--border-subtle); border-radius:11px; background:var(--surface); }
  .workflow-schedule-main { display:grid; gap:4px; min-width:0; }
  .workflow-schedule-main strong { color:var(--text-primary); font-size:12px; }
  .workflow-schedule-main span { color:var(--text-secondary); font-size:11px; }
  .workflow-schedule-main small { color:var(--text-muted); font-size:10px; line-height:1.4; overflow-wrap:anywhere; }
  .workflow-schedule-actions { display:flex; align-items:center; justify-content:flex-end; gap:6px; flex-wrap:wrap; }
  .workflow-schedule-actions > span { padding:4px 7px; border:1px solid var(--border-subtle); border-radius:20px; color:var(--text-muted); font-size:9px; }
  .workflow-schedule-actions > span.run-complete { color:#9bc9a8; border-color:rgba(100,170,120,.35); }
  .workflow-schedule-actions > span.run-warning { color:#d9b77b; border-color:rgba(190,150,75,.4); }
  .schedule-editor { display:grid; gap:12px; }
  .workflow-schedule-fields { display:grid; grid-template-columns:1fr 1fr; gap:12px; }
  .workflow-days { display:flex; gap:12px; flex-wrap:wrap; margin:0; padding:10px 12px; border:1px solid var(--border-subtle); border-radius:9px; }
  .workflow-days legend { padding:0 5px; color:var(--text-muted); font-size:9px; letter-spacing:.08em; }
  .workflow-days label,.workflow-schedule-enabled { display:flex; align-items:center; gap:6px; color:var(--text-secondary); font-size:11px; }
  .workflow-schedule-enabled { margin-top:2px; }
  .workflow-editor-actions { display:flex; gap:8px; flex-wrap:wrap; }
  @media(max-width:700px) { .workflow-runtime-card { grid-template-columns:1fr; } .workflow-schedule-card { align-items:flex-start; flex-direction:column; } .workflow-schedule-actions { justify-content:flex-start; } .workflow-schedule-fields { grid-template-columns:1fr; } }
</style>
