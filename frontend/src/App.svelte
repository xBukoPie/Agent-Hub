<script lang="ts">
  import {
    Activity, ArrowRight, ArrowUpRight, BookOpen, Bot, Check, ChevronDown,
    ChevronRight, CircleHelp, Cloud, Cpu, Database, FileText, FileAudio, Video, FolderKanban,
    GitBranch, Globe, Layers3, LockKeyhole, MessageSquare, MoreHorizontal, Network,
    Paperclip, PanelLeftClose, PanelLeftOpen, Plug, Plus, Search, Send, Settings, Square,
    ShieldCheck, SlidersHorizontal, Sparkles, Workflow, X
  } from '@lucide/svelte';
  import { onMount, tick } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { listSkillResources, readSkillResource, type SkillResource, type SkillResourceContent } from './lib/skillResources';
  import Swarms from './lib/Swarms.svelte';
  import Workflows from './lib/Workflows.svelte';
  import Integrations from './lib/Integrations.svelte';
  import Knowledge from './lib/Knowledge.svelte';
  import { getProject, listProjects, createProject, updateProject, archiveProject, restoreProject, deleteProject, getProjectAssociations, getProjectExecutionAssociations, addConversationToProject, removeConversationFromProject, setConversationProjectContext, getConversationProjectContext, addMediaAssetToProject, removeMediaAssetFromProject, addAgentTaskToProject, removeAgentTaskFromProject, addSwarmRunToProject, removeSwarmRunFromProject, type Project, type ProjectAssociations, type ProjectExecutionAssociations } from './lib/backend';
  import { getAppearance, getHealth, updateAppearance, getRoutingPreference, updateRoutingPreference, setConversationRoutingPreference, getExecutionPolicy, updateExecutionPolicy, getUsageOverview, listProviders, saveProvider, setProviderEnabled, deleteProvider, testProviderConnection, listProviderModels, refreshProviderModels, testProviderModel, listCapabilityEvidence, clearCapabilityEvidence, saveProviderCredential, listConversations, getConversation, renameConversation, deleteConversation, sendChatMessage, sendChatMessageWithAttachments, sendAutoChatMessageWithAttachments, sendChatMessageWithMediaAssets, sendAutoChatMessageWithMediaAssets, sendChatMessageWithAttachmentsAndMediaAssets, sendAutoChatMessageWithAttachmentsAndMediaAssets, importMediaAsset, getMediaAssetContent, listMediaAssets, deleteMediaAsset, sendAutoChatMessage, sendChatMessageWithKnowledge, cancelChatMessage, type ImageAttachment, type MediaAssetReference, type Appearance, type RoutingPreference, type ExecutionPolicy, type UsageOverview, type ProviderInfo, type ProviderConnectionResult, type ProviderModel, type ModelTestResult, type CapabilityEvidence, type Conversation, type ConversationSummary, type ConversationMessage, type AgentProfile, listAgentProfiles, saveAgentProfile, deleteAgentProfile, runProfileTask, cancelProfileTask, approveToolTask, rejectToolTask, listTaskHistory, listSwarmRuns, getTaskHistory, deleteTaskHistory, type AgentTaskResult, type TaskHistorySummary, type TaskHistoryRecord, type SwarmRun, type InstalledSkill, type SkillPreview, type SkillInstructions, type SkillUpdatePreview, refreshSkills, getAgentSkills, getAgentSkillAssignments, setGlobalSkillEnabled, setAgentSkillEnabled, installSkillFromDirectory, importSkillFromZIP, importSkillFromGitHub, stageSkillUpdate, getStagedSkillUpdate, applyStagedSkillUpdate, discardStagedSkillUpdate, uninstallSkill, previewSkillInstructions, markSkillReviewed, loadSkillInstructions, listTools, getAgentToolPermissions, setAgentToolPermission, type ToolDefinition, getUpdateStatus, checkForUpdates, downloadAndInstallUpdate, confirmUpdateStartup, type UpdateStatus } from './lib/backend';

  type PageId = 'chat' | 'projects' | 'knowledge' | 'agents' | 'swarms' | 'workflows' | 'integrations' | 'models' | 'activity' | 'settings';
  type NavItem = { id: PageId; label: string; icon: any };

  const navGroups: { label: string; items: NavItem[] }[] = [
    { label: 'Workspace', items: [
      { id: 'chat', label: 'Chat', icon: MessageSquare },
      { id: 'projects', label: 'Projects', icon: FolderKanban },
      { id: 'knowledge', label: 'Knowledge', icon: BookOpen }
    ]},
    { label: 'Execution', items: [
      { id: 'agents', label: 'Agents', icon: Bot },
      { id: 'swarms', label: 'Swarm workspace', icon: Workflow },
      { id: 'workflows', label: 'Workflows', icon: Workflow }
    ]},
    { label: 'Ecosystem', items: [
      { id: 'integrations', label: 'Integrations', icon: Plug },
      { id: 'models', label: 'Models', icon: Cpu }
    ]},
    { label: 'System', items: [
      { id: 'activity', label: 'Activity', icon: Activity },
      { id: 'settings', label: 'Settings', icon: Settings }
    ]}
  ];

  const pageMeta: Record<PageId, { title: string; description: string }> = {
    chat: { title: 'Chat', description: 'A shared workspace for conversations and tasks.' },
    projects: { title: 'Projects', description: 'Keep conversations, files, and context organized around the work.' },
    knowledge: { title: 'Knowledge', description: 'Local-first notes and sources for relevant project context.' },
    agents: { title: 'Agents', description: 'Manage reusable agent profiles, responsibilities, and permissions.' },
    swarms: { title: 'Swarm workspace', description: 'Coordinate independent agents through one visible task space.' },
    workflows: { title: 'Workflows', description: 'Build reusable, ordered sequences of agent tasks.' },
    integrations: { title: 'Integrations', description: 'Connect the tools and environments that extend agent execution.' },
    models: { title: 'Models', description: 'Explore providers, model capabilities, and routing preferences.' },
    activity: { title: 'Activity', description: 'Review the events and decisions across the workspace.' },
    settings: { title: 'Settings', description: 'Configure the application experience and workspace defaults.' }
  };



  let activePage: PageId = 'chat';
  let sidebarCollapsed = false;
  let searchOpen = false;
  let helpOpen = false;
  let searchTerm = '';
  let searchInput: HTMLInputElement | undefined;
  let selectedProviderId = '__auto__';
  let selectedModelId = '';
  let conversations: ConversationSummary[] = [];
  let activeConversationId = '';
  let activeConversation: Conversation | null = null;
  let chatMessages: ConversationMessage[] = [];
  let chatBusy = false;
  let activeChatRequestId = '';
  let chatTranscript: HTMLDivElement | undefined;
  let chatStreamStarted = false;
  let chatError = '';
  let chatKnowledgeEnabled = false;
  let chatProjectId = '';
  let chatProjects: Project[] = [];
  let chatKnowledgeQuery = '';
  let composer = '';
  let selectedImages: ImageAttachment[] = [];
  let imageInput: HTMLInputElement | undefined;
  let selectedMediaAssets: { asset: MediaAssetReference; previewURL: string }[] = [];
  let audioInput: HTMLInputElement | undefined;
  let videoInput: HTMLInputElement | undefined;
  let mediaSources: Record<string, string> = {};
  let workspaceMediaAssets: MediaAssetReference[] = [];
  let projects: Project[] = [];
  let projectsLoading = false;
  let projectsError = '';
  let showArchivedProjects = false;
  let projectFormOpen = false;
  let projectFormBusy = false;
  let editingProjectId = '';
  let projectDraft = { name: '', description: '' };
  let activeProject: Project | null = null;
  let knowledgeProjectId = '';
  let projectAssociations: ProjectAssociations | null = null;
  let projectDetailLoading = false;
  let projectAssociationBusy = false;
  let projectConversationSelection = '';
  let projectMediaSelection = '';
  let projectExecutionAssociations: ProjectExecutionAssociations | null = null;
  let projectAgentTaskHistory: TaskHistorySummary[] = [];
  let projectSwarmRunHistory: SwarmRun[] = [];
  let projectAgentTaskSelection = '';
  let projectSwarmRunSelection = '';
  let focusedSwarmRunId = '';
  let workspaceMediaOpen = false;
  let imageReadBusy = false;
  let notice = '';
  let noticeTimer: ReturnType<typeof setTimeout> | undefined;
  let compactMode = false;
  let showHints = true;
  let reduceMotion = false;
  let updateStatus: UpdateStatus = { currentVersion: '0.1.0', channel: 'stable', state: 'idle', message: 'Update checks run only when requested.', canInstall: false };
  let updateChecking = false;
  let updateInstalling = false;
  let updateProgress = { downloaded: 0, total: 0, bytesPerSecond: 0, etaSeconds: 0 };
  let isPageLoading = false;
  let loadingTimer: ReturnType<typeof setTimeout> | undefined;
  let backendAvailable = false;
  let backendStatus = 'Checking backend';
  let providers: ProviderInfo[] = [];
  let providerModelsById: Record<string, ProviderModel[]> = {};
  let discoveringProviders: Record<string, boolean> = {};
  let providerDiscoveryErrors: Record<string, string> = {};
  let testingAllProviders = false;
  let cancelProviderBatchTesting = false;
  let providerBatchProgress = { completed: 0, total: 0, current: '' };
  let testingAllModels = false;
  let cancelBatchTesting = false;
  let batchTestProgress = { completed: 0, total: 0, current: '' };
  let providerFormOpen = false;
  let providerFormBusy = false;
  let editingProviderId = '';
  let providerApiKey = '';
  let providerDraft: { id: string; name: string; kind: 'openai-compatible' | 'cloudflare-workers-ai'; baseUrl: string; accountId: string; enabled: boolean } = {
    id: '', name: '', kind: 'openai-compatible', baseUrl: 'https://api.openai.com/v1', accountId: '', enabled: true
  };
  let providerConnection: Record<string, ProviderConnectionResult> = {};
  let providerError = '';
  let modelSearchTerm = '';
  let modelAvailabilityFilter = 'all';
  let modelPricingFilter = 'all';
  let modelTests: Record<string, ModelTestResult> = {};
  let capabilityEvidence: CapabilityEvidence[] = [];
  let capabilityEvidenceLoading = false;
  let clearingCapabilityEvidence: Record<string, boolean> = {};
  let testingModels: Record<string, boolean> = {};
  let executionPolicy: ExecutionPolicy = {
    mode: 'automatic',
    budgetWindow: 'monthly',
    allowExternalProviders: true,
    requireApprovalForExternalData: true,
    requireApprovalForUnknownCost: true,
    maxRequests: 0,
    maxTokens: 0
  };
  let policySaving = false;
  let routingPreference: RoutingPreference = 'balance';
  let routingPreferenceSaving = false;
  let conversationRoutingPreferenceSaving = false;
  let usageWindow: 'lifetime' | 'daily' | 'monthly' = 'monthly';
  let usageOverview: UsageOverview | null = null;
  let usageLoading = false;
  let installedSkills: InstalledSkill[] = [];
  let skillAssignments: { agentId: string; globalEnabled?: Record<string, boolean>; localEnabled?: Record<string, boolean> } = { agentId: 'agent-a' };
  let skillsLoading = false;
  let skillAgentId = 'agent-a';
  let skillError = '';
  let savingSkill = '';
  let skillPreview: SkillPreview | null = null;
  let skillUpdatePreview: SkillUpdatePreview | null = null;
  let loadedSkillInstructions: SkillInstructions | null = null;
  let skillPreviewError = '';
  let skillActionBusy = '';
  let pendingSkillUninstall = '';
  let skillResources: SkillResource[] = [];
  let skillResourcesLoading = false;
  let selectedSkillResource: SkillResourceContent | null = null;
  let skillResourcesError = '';
  let skillImportPath = '';
  let skillImportScope: 'global' | 'agent' = 'global';
  let skillImportBusy = false;
  let skillZIPPath = '';
  let skillGitHubURL = '';
  let skillGitHubRef = 'HEAD';
  let agentProfiles: AgentProfile[] = [];
  let agentProfilesLoading = false;
  let agentProfileBusy = false;
  let agentProfileError = '';
  let agentProfileFormOpen = false;
  let editingAgentId = '';
  let agentProfileDraft = {
    id: '', name: '', description: '', instructions: '',
    providerId: '', modelId: '', skillNamesText: ''
  };
  let selectedTaskAgentId = '';
  let taskPrompt = '';
  let agentTaskAutoRouting = false;
  let agentKnowledgeEnabled = false;
  let agentKnowledgeProjectId = '';
  let agentKnowledgeQuery = '';
  let agentTaskBusy = false;
  let agentTaskApprovalBusy = false;
  let activeAgentTaskId = '';
  let agentTaskStream = '';
  let agentTaskResult: AgentTaskResult | null = null;
  let agentTaskError = '';
  let agentTaskHistory: TaskHistorySummary[] = [];
  let agentTaskHistoryOffset = 0;
  let agentTaskHistoryHasMore = false;
  let agentTaskHistoryLoading = false;
  let agentTaskHistoryError = '';
  let selectedTaskHistory: TaskHistoryRecord | null = null;
  let taskHistoryBusyId = '';
  let registeredTools: ToolDefinition[] = [];
  let toolPermissionAgentId = '';
  let agentAllowedTools: string[] = [];
  let toolPermissionsLoading = false;
  let toolPermissionBusyId = '';
  let toolPermissionsError = '';

  $: activeTitle = pageMeta[activePage].title;
  $: unlinkedProjectConversations = conversations.filter((item) => !projectAssociations?.conversationIds.includes(item.id));
  $: unlinkedProjectMediaAssets = workspaceMediaAssets.filter((item) => !projectAssociations?.mediaAssetIds.includes(item.id));
  $: unlinkedProjectAgentTasks = projectAgentTaskHistory.filter((item) => !projectExecutionAssociations?.agentTaskIds.includes(item.taskId));
  $: unlinkedProjectSwarmRuns = projectSwarmRunHistory.filter((item) => !projectExecutionAssociations?.swarmRunIds.includes(item.id));
  $: searchResults = navGroups.flatMap((group) => group.items).filter((item) =>
    item.label.toLowerCase().includes(searchTerm.toLowerCase())
  );
  $: totalDiscoveredModels = Object.values(providerModelsById).reduce((total, models) => total + models.length, 0);
  $: allEnabledModels = providers.filter((provider) => provider.enabled).flatMap((provider) => providerModelsById[provider.id] ?? []);
  $: selectableModels = allEnabledModels.filter((model) => !model.capabilitiesKnown || (model.capabilities.textInput && model.capabilities.textOutput));
  $: selectableProviders = providers.filter((provider) => provider.enabled && selectableModels.some((model) => model.ref.providerId === provider.id));
  $: visibleSkills = installedSkills.filter((skill) => skill.scope === 'global' || skill.agentId === skillAgentId);
  $: selectedProviderModels = selectableModels.filter((model) => model.ref.providerId === selectedProviderId);
  function modelMatchesFilters(model: ProviderModel): boolean {
    const query = modelSearchTerm.trim().toLowerCase();
    const key = modelKey(model);
    const availability = modelTests[key]?.availability ?? model.availability;
    return (!query || model.name.toLowerCase().includes(query) || model.ref.id.toLowerCase().includes(query))
      && (modelAvailabilityFilter === 'all' || availability === modelAvailabilityFilter)
      && (modelPricingFilter === 'all' || model.pricing.status === modelPricingFilter);
  }

  function filteredModelsForProvider(providerId: string): ProviderModel[] {
    return (providerModelsById[providerId] ?? []).filter(modelMatchesFilters);
  }

  function formatUnitTotals(values: Record<string, number> | null | undefined): string {
    if (!values) return '—';
    const entries = Object.entries(values);
    return entries.length
      ? entries.map(([unit, amount]) => amount.toLocaleString() + ' ' + unit).join(', ')
      : '—';
  }

  async function loadBackendState() {
    try {
      const [health, appearance, policy, routePreference] = await Promise.all([getHealth(), getAppearance(), getExecutionPolicy(), getRoutingPreference()]);
      if (health.status !== 'ok') throw new Error('Backend health check failed');

      backendAvailable = true;
      backendStatus = 'Backend ready';
      routingPreference = routePreference || 'balance';
      compactMode = appearance.compactMode;
      showHints = appearance.showHints;
      reduceMotion = appearance.reduceMotion;
      executionPolicy = {
        ...policy,
        budgetWindow: policy.budgetWindow || 'monthly',
        maxRequests: policy.maxRequests ?? 0,
        maxTokens: policy.maxTokens ?? 0
      };
      usageWindow = executionPolicy.budgetWindow;
      await Promise.all([loadProviders(), loadUsageOverview(usageWindow), loadSkillData(), loadAgentProfiles(), loadTaskHistory(), loadWorkspaceMediaAssets(), loadProjects()]);
      await loadConversations();
      // Check the signed GitHub release channel once after desktop startup.
      // Failures remain visible in Settings without interrupting the workspace.
      void checkApplicationUpdates(true);
    } catch {
      backendAvailable = false;
      backendStatus = 'Preview mode';
    }
  }

  async function loadProviders() {
    try {
      providers = await listProviders();
      const validIds = new Set(providers.map((provider) => provider.id));
      providerModelsById = Object.fromEntries(Object.entries(providerModelsById).filter(([id]) => validIds.has(id)));
      modelTests = Object.fromEntries(Object.entries(modelTests).filter(([key]) => validIds.has(key.split('/')[0])));
      providerDiscoveryErrors = {};
      // Load cached catalogs on startup. Network discovery is reserved for
      // explicit refresh actions or a changed provider/credential fingerprint.
      for (const provider of providers) {
        if (!provider.enabled) continue;
        await loadCachedProviderModels(provider.id);
      }
      await loadCapabilityEvidence();
      const canUseText = (model: ProviderModel) => !model.capabilitiesKnown || (model.capabilities.textInput && model.capabilities.textOutput);
      const availableProviders = providers.filter((provider) => provider.enabled && (providerModelsById[provider.id] ?? []).some(canUseText));
      if (selectedProviderId !== '__auto__' && !availableProviders.some((provider) => provider.id === selectedProviderId)) {
        selectedProviderId = availableProviders[0]?.id ?? '';
      }
      const availableModels = (providerModelsById[selectedProviderId] ?? []).filter(canUseText);
      if (selectedProviderId !== '__auto__' && !availableModels.some((model) => model.ref.id === selectedModelId)) {
        selectedModelId = availableModels[0]?.ref.id ?? '';
      }
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not load provider configuration.');
    }
  }

  async function loadCapabilityEvidence() {
    if (!backendAvailable) {
      capabilityEvidence = [];
      return;
    }
    capabilityEvidenceLoading = true;
    try {
      capabilityEvidence = await listCapabilityEvidence();
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not load runtime capability evidence.');
    } finally {
      capabilityEvidenceLoading = false;
    }
  }

  function capabilityEvidenceKey(providerId: string, modelId: string): string {
    return providerId + '/' + modelId;
  }

  function modelToolCallingEvidenceLabel(model: ProviderModel): string {
    const details = (model.capabilityDetails ?? []).filter((detail) => detail.operation === 'tool-calling' && detail.direction === 'input');
    const runtime = details.find((detail) => detail.source === 'runtime');
    if (runtime?.verification === 'verified') return 'Runtime verified';
    if (runtime?.verification === 'unsupported') return 'Runtime unsupported';
    if (details.some((detail) => detail.verification === 'stale')) return 'Stale declaration';
    if (details.some((detail) => detail.source !== 'runtime' && detail.verification === 'declared')) return 'Provider declared';
    return 'Unknown';
  }

  function capabilityEvidenceProviderName(providerId: string): string {
    return providers.find((provider) => provider.id === providerId)?.name ?? providerId;
  }

  async function clearModelCapabilityEvidence(evidence: CapabilityEvidence) {
    const key = capabilityEvidenceKey(evidence.providerId, evidence.modelId);
    if (clearingCapabilityEvidence[key]) return;
    clearingCapabilityEvidence = { ...clearingCapabilityEvidence, [key]: true };
    try {
      await clearCapabilityEvidence(evidence.providerId, evidence.modelId);
      capabilityEvidence = await listCapabilityEvidence();
      const provider = providers.find((item) => item.id === evidence.providerId);
      if (provider?.enabled) {
        await loadCachedProviderModels(provider.id);
      } else {
        providerModelsById = {
          ...providerModelsById,
          [evidence.providerId]: (providerModelsById[evidence.providerId] ?? []).map((model) => ({
            ...model,
            capabilityDetails: (model.capabilityDetails ?? []).filter((detail) => detail.source !== 'runtime')
          }))
        };
      }
      showNotice('Runtime capability evidence cleared. Provider declarations were not changed.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not clear runtime capability evidence.');
    } finally {
      clearingCapabilityEvidence = { ...clearingCapabilityEvidence, [key]: false };
    }
  }

  async function loadCachedProviderModels(providerId: string) {
    try {
      const models = await listProviderModels(providerId);
      providerModelsById = { ...providerModelsById, [providerId]: models };
      providerDiscoveryErrors = { ...providerDiscoveryErrors, [providerId]: '' };
    } catch (error) {
      providerDiscoveryErrors = {
        ...providerDiscoveryErrors,
        [providerId]: error instanceof Error ? error.message : 'Cached model catalog could not be loaded.'
      };
    }
  }

  async function discoverProviderModels(providerId: string) {
    discoveringProviders = { ...discoveringProviders, [providerId]: true };
    providerDiscoveryErrors = { ...providerDiscoveryErrors, [providerId]: '' };
    try {
      const models = await refreshProviderModels(providerId);
      providerModelsById = { ...providerModelsById, [providerId]: models };
    } catch (error) {
      providerDiscoveryErrors = {
        ...providerDiscoveryErrors,
        [providerId]: error instanceof Error ? error.message : 'Model discovery failed.'
      };
    } finally {
      discoveringProviders = { ...discoveringProviders, [providerId]: false };
    }
  }

  function openProviderForm(provider?: ProviderInfo) {
    editingProviderId = provider?.id ?? '';
    providerError = '';
    providerApiKey = '';
    providerDraft = provider ? {
      id: provider.id,
      name: provider.name,
      kind: provider.kind === 'cloudflare-workers-ai' ? 'cloudflare-workers-ai' : 'openai-compatible',
      baseUrl: provider.baseUrl,
      accountId: provider.cloudflareWorkersAI?.accountId ?? '',
      enabled: provider.enabled
    } : {
      id: '', name: '', kind: 'openai-compatible', baseUrl: 'https://api.openai.com/v1', accountId: '', enabled: true
    };
    providerFormOpen = true;
  }

  async function saveProviderForm() {
    if (providerFormBusy) return;
    providerFormBusy = true;
    providerError = '';
    try {
      if (!editingProviderId && providers.some((provider) => provider.id === providerDraft.id.trim())) {
        providerError = 'A provider with this ID already exists. Edit the existing provider instead.';
        return;
      }
      const saved = await saveProvider({
        id: providerDraft.id,
        name: providerDraft.name,
        kind: providerDraft.kind,
        baseUrl: providerDraft.kind === 'openai-compatible' ? providerDraft.baseUrl : undefined,
        cloudflareWorkersAI: providerDraft.kind === 'cloudflare-workers-ai' ? { accountId: providerDraft.accountId } : undefined,
        enabled: providerDraft.enabled
      });
      if (providerApiKey.trim()) {
        try {
          await saveProviderCredential(saved.id, providerApiKey);
        } catch (error) {
          await loadProviders();
          providerError = 'Provider details were saved, but the API key could not be stored: ' + (error instanceof Error ? error.message : 'credential storage failed');
          return;
        }
      }
      await loadProviders();
      providerFormOpen = false;
      showNotice(providerApiKey.trim() ? 'Provider configuration and credential saved.' : 'Provider configuration saved.');
      providerApiKey = '';
    } catch (error) { providerError = error instanceof Error ? error.message : 'Could not save provider configuration.'; }
    finally { providerFormBusy = false; }
  }

  async function checkProvider(providerId: string, fromBatch = false) {
    if (testingAllModels || (testingAllProviders && !fromBatch)) return;
    providerConnection = { ...providerConnection, [providerId]: { providerId, status: 'checking', message: 'Testing provider connection…', modelCount: 0 } };
    try { providerConnection = { ...providerConnection, [providerId]: await testProviderConnection(providerId) }; }
    catch (error) { providerConnection = { ...providerConnection, [providerId]: { providerId, status: 'error', message: error instanceof Error ? error.message : 'Connection test failed.', modelCount: 0 } }; }
  }

  async function testAllProviders() {
    const targets = [...providers];
    if (!targets.length || testingAllProviders || testingAllModels) return;
    testingAllProviders = true;
    cancelProviderBatchTesting = false;
    providerBatchProgress = { completed: 0, total: targets.length, current: '' };
    try {
      // Check sequentially to avoid creating a burst of requests against provider endpoints.
      for (const provider of targets) {
        if (cancelProviderBatchTesting) break;
        providerBatchProgress = { ...providerBatchProgress, current: provider.name };
        await checkProvider(provider.id, true);
        providerBatchProgress = { ...providerBatchProgress, completed: providerBatchProgress.completed + 1 };
      }
    } finally {
      testingAllProviders = false;
      providerBatchProgress = {
        ...providerBatchProgress,
        current: cancelProviderBatchTesting ? 'Stopped by user' : 'Completed'
      };
    }
  }

  function modelKey(model: ProviderModel): string {
    return model.ref.providerId + '/' + model.ref.id;
  }

  async function runModelTest(model: ProviderModel) {
    const key = modelKey(model);
    testingModels = { ...testingModels, [key]: true };
    try {
      const result = await testProviderModel(model.ref.providerId, model.ref.id, true);
      modelTests = { ...modelTests, [key]: result };
    } catch (error) {
      modelTests = {
        ...modelTests,
        [key]: {
          providerId: model.ref.providerId,
          modelId: model.ref.id,
          status: 'error',
          availability: 'unknown',
          message: error instanceof Error ? error.message : 'Model test failed.',
          testedAt: new Date().toISOString(),
          inputTokens: 0,
          outputTokens: 0
        }
      };
    } finally {
      testingModels = { ...testingModels, [key]: false };
    }
  }

  async function testAllModels() {
    const models = allEnabledModels;
    if (!models.length || testingAllModels || testingAllProviders) return;
    const confirmed = window.confirm(
      'Test all ' + models.length + ' discovered models across enabled providers? Each test sends a generation request and may consume quota or incur charges. Tests run sequentially.'
    );
    if (!confirmed) return;
    testingAllModels = true;
    cancelBatchTesting = false;
    batchTestProgress = { completed: 0, total: models.length, current: '' };
    try {
      for (const model of models) {
        if (cancelBatchTesting) break;
        batchTestProgress = { ...batchTestProgress, current: model.ref.providerId + ' / ' + model.ref.id };
        await runModelTest(model);
        batchTestProgress = { ...batchTestProgress, completed: batchTestProgress.completed + 1 };
      }
    } finally {
      testingAllModels = false;
      batchTestProgress = { ...batchTestProgress, current: cancelBatchTesting ? 'Stopped by user' : 'Completed' };
    }
  }

  async function checkModel(model: ProviderModel) {
    if (testingAllProviders) return;
    const key = modelKey(model);
    if (testingModels[key] || testingAllModels) return;
    const confirmed = window.confirm('This sends one short generation request to the provider. It may consume quota or incur charges. Continue?');
    if (!confirmed) return;
    await runModelTest(model);
  }

  function modelAvailabilityLabel(model: ProviderModel): string {
    const result = modelTests[modelKey(model)];
    if (result) {
      if (result.status === 'available') return 'Ready · test succeeded';
      if (result.status === 'unavailable') return 'Unavailable';
      if (result.status === 'authentication_required') return 'Authentication required';
      if (result.status === 'rate_limited') return 'Temporary error · rate limited';
      if (result.status === 'disabled') return 'Provider disabled';
      if (result.status === 'not_found') return 'Provider not found';
      if (result.status === 'approval_required') return 'Approval required';
      if (result.status === 'blocked') return 'Blocked by policy';
      return 'Temporary error · test failed';
    }
    switch (model.status) {
      case 'ready': return 'Ready';
      case 'paid': return 'Paid';
      case 'exhausted': return 'Exhausted';
      case 'unavailable': return 'Unavailable';
      case 'temporary_error': return 'Temporary error';
      case 'listed': return 'Listed · not verified';
      default: return model.availability === 'unavailable' ? 'Unavailable' : 'Listed · not verified';
    }
  }

  function modelPricingLabel(model: ProviderModel): string {
    if (model.pricing.status === 'free') return 'Free';
    if (model.pricing.status === 'paid') {
      const input = model.pricing.inputPerMillion;
      const output = model.pricing.outputPerMillion;
      if (input !== undefined || output !== undefined) {
        const currency = model.pricing.currency || 'USD';
        return `Paid · ${currency} ${input ?? '—'} / ${output ?? '—'} per 1M`;
      }
      return 'Paid · rate not reported';
    }
    return 'Unknown';
  }

  function modelCapabilitiesLabel(model: ProviderModel): string {
    if (!model.capabilitiesKnown) return 'Unknown';
    const capabilityEntries: Array<[string, boolean]> = [
      ['Text input', model.capabilities.textInput],
      ['Text output', model.capabilities.textOutput],
      ['Image input', model.capabilities.imageInput],
      ['Audio input', model.capabilities.audioInput],
      ['Audio output', model.capabilities.audioOutput],
      ['Tool calling', model.capabilities.toolCalling],
      ['Structured output', model.capabilities.structuredOutput]
    ];
    const supported = capabilityEntries.filter(([, enabled]) => enabled).map(([label]) => label);
    return supported.length ? supported.join(', ') : 'None reported as supported';
  }

  async function toggleProvider(provider: ProviderInfo) {
    try { await setProviderEnabled(provider.id, !provider.enabled); await loadProviders(); showNotice(provider.enabled ? 'Provider disabled.' : 'Provider enabled.'); }
    catch (error) { showNotice(error instanceof Error ? error.message : 'Could not update provider.'); }
  }

  async function removeProvider(provider: ProviderInfo) {
    if (!window.confirm('Remove ' + provider.name + ' and its saved API key?')) return;
    try {
      await deleteProvider(provider.id); await loadProviders();
      delete providerConnection[provider.id];
      const nextCatalogs = { ...providerModelsById };
      delete nextCatalogs[provider.id];
      providerModelsById = nextCatalogs;
      modelTests = Object.fromEntries(Object.entries(modelTests).filter(([key]) => !key.startsWith(provider.id + '/')));
      showNotice('Provider and saved credential removed.');
    } catch (error) { showNotice(error instanceof Error ? error.message : 'Could not remove provider.'); }
  }
  async function loadAgentProfiles() {
    if (!backendAvailable) return;
    agentProfilesLoading = true;
    agentProfileError = '';
    try {
      agentProfiles = await listAgentProfiles();
      if (!selectedTaskAgentId || !agentProfiles.some((profile) => profile.id === selectedTaskAgentId)) {
        selectedTaskAgentId = agentProfiles[0]?.id ?? '';
      }
      if (!toolPermissionAgentId || !agentProfiles.some((profile) => profile.id === toolPermissionAgentId)) {
        toolPermissionAgentId = selectedTaskAgentId;
      }
      await loadToolPermissions();
    } catch (error) {
      agentProfileError = error instanceof Error ? error.message : 'Could not load agent profiles.';
    } finally {
      agentProfilesLoading = false;
    }
  }

  async function loadToolPermissions() {
    if (!backendAvailable || !toolPermissionAgentId) {
      registeredTools = [];
      agentAllowedTools = [];
      return;
    }
    toolPermissionsLoading = true;
    toolPermissionsError = '';
    try {
      const [tools, allowed] = await Promise.all([
        listTools(),
        getAgentToolPermissions(toolPermissionAgentId)
      ]);
      registeredTools = tools;
      agentAllowedTools = allowed;
    } catch (error) {
      toolPermissionsError = error instanceof Error ? error.message : 'Could not load tool permissions.';
    } finally {
      toolPermissionsLoading = false;
    }
  }

  async function toggleAgentToolPermission(tool: ToolDefinition) {
    if (!toolPermissionAgentId || toolPermissionBusyId) return;
    const currentlyAllowed = agentAllowedTools.includes(tool.id);
    toolPermissionBusyId = tool.id;
    toolPermissionsError = '';
    try {
      await setAgentToolPermission(toolPermissionAgentId, tool.id, !currentlyAllowed);
      agentAllowedTools = currentlyAllowed
        ? agentAllowedTools.filter((id) => id !== tool.id)
        : [...agentAllowedTools, tool.id];
      showNotice(currentlyAllowed ? 'Tool access revoked for this agent.' : 'Tool access granted to this agent.');
    } catch (error) {
      toolPermissionsError = error instanceof Error ? error.message : 'Could not update tool permission.';
    } finally {
      toolPermissionBusyId = '';
    }
  }

  async function loadTaskHistory(reset = true) {
    if (!backendAvailable || agentTaskHistoryLoading) return;
    agentTaskHistoryLoading = true;
    agentTaskHistoryError = '';
    const offset = reset ? 0 : agentTaskHistoryOffset;
    try {
      const page = await listTaskHistory(50, offset);
      agentTaskHistory = reset ? page : [...agentTaskHistory, ...page];
      agentTaskHistoryOffset = offset + page.length;
      agentTaskHistoryHasMore = page.length === 50;
    } catch (error) {
      agentTaskHistoryError = error instanceof Error ? error.message : 'Could not load task history.';
    } finally {
      agentTaskHistoryLoading = false;
    }
  }

  async function openTaskHistory(taskId: string) {
    if (!backendAvailable) return;
    try {
      selectedTaskHistory = await getTaskHistory(taskId);
      agentTaskHistoryError = '';
    } catch (error) {
      agentTaskHistoryError = error instanceof Error ? error.message : 'Could not open this task record.';
    }
  }

  async function removeTaskHistory(item: TaskHistorySummary) {
    if (taskHistoryBusyId) return;
    if (!window.confirm('Delete this saved task history record? This cannot be undone.')) return;
    taskHistoryBusyId = item.taskId;
    try {
      await deleteTaskHistory(item.taskId);
      if (selectedTaskHistory?.taskId === item.taskId) selectedTaskHistory = null;
      await loadTaskHistory();
    } catch (error) {
      agentTaskHistoryError = error instanceof Error ? error.message : 'Could not delete task history.';
    } finally {
      taskHistoryBusyId = '';
    }
  }

  function taskStatusLabel(status: string) {
    return status.replace(/_/g, ' ');
  }

  async function runSelectedAgentTask() {
    const profile = agentProfiles.find((item) => item.id === selectedTaskAgentId);
    const task = taskPrompt.trim();
    if (!backendAvailable || !profile || !task || agentTaskBusy) return;
    if (!agentTaskAutoRouting && (!profile.providerId || !profile.modelId)) {
      agentTaskError = 'Set a preferred provider and model in this agent profile, or enable Auto routing for this task.';
      return;
    }
    if (agentKnowledgeEnabled && (!agentKnowledgeProjectId || !agentKnowledgeQuery.trim())) {
      agentTaskError = 'Choose an active Project and enter a Knowledge search query, or turn off Knowledge context.';
      return;
    }
    agentTaskBusy = true;
    agentTaskError = '';
    agentTaskResult = null;
    agentTaskStream = '';
    const taskId = crypto.randomUUID();
    activeAgentTaskId = taskId;
    const request = { taskId, agentId: profile.id, task, consent: false, auto: agentTaskAutoRouting, knowledgeProjectId: agentKnowledgeEnabled ? agentKnowledgeProjectId : undefined, knowledgeQuery: agentKnowledgeEnabled ? agentKnowledgeQuery.trim() : undefined };
    try {
      let result = await runProfileTask(request);
      const toolApprovalPending = result.toolExecutions?.some((execution) => execution.status === 'approval_required') ?? false;
      if (result.status === 'approval_required' && !toolApprovalPending) {
        const provider = providers.find((item) => item.id === result.providerId);
        const approved = window.confirm(
          'This task will send the task and selected reviewed skill instructions' +
          (agentKnowledgeEnabled ? ', plus matching Project Knowledge excerpts' : '') +
          ' to ' + (provider?.name ?? result.providerId) + ' using ' + result.modelId + '. The request may consume quota or incur charges. Continue?'
        );
        if (!approved) { agentTaskResult = result; return; }
        result = await runProfileTask({ ...request, providerId: result.providerId, modelId: result.modelId, consent: true });
      }
      agentTaskResult = result;
      if (result.status === 'generated') taskPrompt = '';
      else if (result.status !== 'approval_required') agentTaskError = result.message || 'The agent task did not complete.';
    } catch (error) {
      agentTaskError = error instanceof Error ? error.message : 'Could not run the agent task.';
    } finally {
      activeAgentTaskId = '';
      agentTaskBusy = false;
      agentKnowledgeEnabled = false;
      await loadTaskHistory();
    }
  }

  async function cancelSelectedAgentTask() {
    if (!activeAgentTaskId) return;
    try {
      const requested = await cancelProfileTask(activeAgentTaskId);
      if (!requested) agentTaskError = 'The task has already completed.';
    } catch (error) {
      agentTaskError = error instanceof Error ? error.message : 'Could not cancel the agent task.';
    }
  }

  async function approvePendingToolTask() {
    if (!agentTaskResult?.taskId || agentTaskApprovalBusy) return;
    agentTaskApprovalBusy = true;
    agentTaskError = '';
    try {
      agentTaskResult = await approveToolTask(agentTaskResult.taskId);
      if (agentTaskResult.status === 'generated') taskPrompt = '';
      else if (agentTaskResult.status !== 'approval_required') agentTaskError = agentTaskResult.message;
    } catch (error) {
      agentTaskError = error instanceof Error ? error.message : 'Could not resume the approved tool task.';
    } finally {
      agentTaskApprovalBusy = false;
      await loadTaskHistory();
    }
  }

  async function rejectPendingToolTask() {
    if (!agentTaskResult?.taskId || agentTaskApprovalBusy) return;
    agentTaskApprovalBusy = true;
    agentTaskError = '';
    try {
      agentTaskResult = await rejectToolTask(agentTaskResult.taskId);
      agentTaskError = '';
    } catch (error) {
      agentTaskError = error instanceof Error ? error.message : 'Could not reject the pending tool call.';
    } finally {
      agentTaskApprovalBusy = false;
      await loadTaskHistory();
    }
  }

  function openAgentProfileForm(profile?: AgentProfile) {
    editingAgentId = profile?.id ?? '';
    agentProfileError = '';
    agentProfileDraft = profile ? {
      id: profile.id,
      name: profile.name,
      description: profile.description ?? '',
      instructions: profile.instructions ?? '',
      providerId: profile.providerId ?? '',
      modelId: profile.modelId ?? '',
      skillNamesText: (profile.skillNames ?? []).join(', ')
    } : {
      id: '', name: '', description: '', instructions: '',
      providerId: selectedProviderId,
      modelId: selectedModelId,
      skillNamesText: ''
    };
    agentProfileFormOpen = true;
  }

  async function saveAgentProfileDraft() {
    if (!backendAvailable || agentProfileBusy) return;
    agentProfileBusy = true;
    agentProfileError = '';
    try {
      const skillNames = [...new Set(agentProfileDraft.skillNamesText.split(',').map((name) => name.trim()).filter(Boolean))];
      const saved = await saveAgentProfile({
        id: agentProfileDraft.id.trim(),
        name: agentProfileDraft.name.trim(),
        description: agentProfileDraft.description.trim(),
        instructions: agentProfileDraft.instructions,
        providerId: agentProfileDraft.providerId,
        modelId: agentProfileDraft.modelId,
        skillNames
      });
      agentProfiles = await listAgentProfiles();
      agentProfileFormOpen = false;
      editingAgentId = '';
      skillAgentId = saved.id;
      await loadSkillData();
      showNotice('Agent profile saved locally.');
    } catch (error) {
      agentProfileError = error instanceof Error ? error.message : 'Could not save agent profile.';
    } finally {
      agentProfileBusy = false;
    }
  }

  async function removeAgentProfile(profile: AgentProfile) {
    if (!backendAvailable || agentProfileBusy) return;
    if (!window.confirm('Delete the "' + profile.name + '" profile? This does not uninstall its skills or delete task history.')) return;
    agentProfileBusy = true;
    agentProfileError = '';
    try {
      await deleteAgentProfile(profile.id);
      agentProfiles = await listAgentProfiles();
      if (editingAgentId === profile.id) agentProfileFormOpen = false;
      showNotice('Agent profile deleted. Installed skills were left unchanged.');
    } catch (error) {
      agentProfileError = error instanceof Error ? error.message : 'Could not delete agent profile.';
    } finally {
      agentProfileBusy = false;
    }
  }

  async function loadSkillData() {
    if (!backendAvailable) return;
    skillsLoading = true;
    skillError = '';
    skillPreview = null;
    skillUpdatePreview = null;
    loadedSkillInstructions = null;
    skillPreviewError = '';
    skillAssignments = { agentId: skillAgentId.trim() };
    try {
      const agentId = skillAgentId.trim();
      installedSkills = (await refreshSkills()) ?? [];
      skillAssignments = await getAgentSkillAssignments(agentId);
      try {
        await getAgentSkills(agentId);
      } catch (error) {
        skillError = error instanceof Error ? error.message : 'Some skill assignments conflict.';
      }
    } catch (error) {
      skillError = error instanceof Error ? error.message : 'Could not load installed skills.';
    } finally {
      skillsLoading = false;
    }
  }

  async function importLocalSkill() {
    if (!backendAvailable || skillImportBusy || !skillImportPath.trim()) return;
    if (skillImportScope === 'agent' && !skillAgentId.trim()) {
      skillError = 'Enter a valid Agent ID before installing an agent-local skill.';
      return;
    }
    skillImportBusy = true;
    skillError = '';
    try {
      const installed = await installSkillFromDirectory(skillImportPath.trim(), skillImportScope, skillImportScope === 'agent' ? skillAgentId.trim() : '');
      skillImportPath = '';
      await loadSkillData();
      showNotice('Installed ' + installed.metadata.name + '. Review its instructions before enabling agent use.');
    } catch (error) {
      skillError = error instanceof Error ? error.message : 'Could not install local skill package.';
    } finally {
      skillImportBusy = false;
    }
  }

  async function importSkillZIP() {
    if (!backendAvailable || skillImportBusy || !skillZIPPath.trim()) return;
    if (skillImportScope === 'agent' && !skillAgentId.trim()) { skillError = 'Enter an Agent ID before installing an agent-local skill.'; return; }
    skillImportBusy = true; skillError = '';
    try {
      const installed = await importSkillFromZIP(skillZIPPath.trim(), skillImportScope, skillImportScope === 'agent' ? skillAgentId.trim() : '');
      skillZIPPath = ''; await loadSkillData();
      showNotice('Imported ' + installed.metadata.name + ' from ZIP. Review its instructions before activation.');
    } catch (error) { skillError = error instanceof Error ? error.message : 'Could not import ZIP skill package.'; }
    finally { skillImportBusy = false; }
  }

  async function importSkillGitHub() {
    if (!backendAvailable || skillImportBusy || !skillGitHubURL.trim()) return;
    if (skillImportScope === 'agent' && !skillAgentId.trim()) { skillError = 'Enter an Agent ID before installing an agent-local skill.'; return; }
    skillImportBusy = true; skillError = '';
    try {
      const installed = await importSkillFromGitHub(skillGitHubURL.trim(), skillGitHubRef.trim() || 'HEAD', skillImportScope, skillImportScope === 'agent' ? skillAgentId.trim() : '');
      skillGitHubURL = ''; skillGitHubRef = 'HEAD'; await loadSkillData();
      showNotice('Imported ' + installed.metadata.name + ' from GitHub. Review its instructions before activation.');
    } catch (error) { skillError = error instanceof Error ? error.message : 'Could not import GitHub skill package.'; }
    finally { skillImportBusy = false; }
  }
  async function openSkillUpdateReview(skill: InstalledSkill) {
    if (!backendAvailable || skillActionBusy || !skillAgentId.trim()) return;
    const key = 'update:' + skill.scope + ':' + skill.agentId + ':' + skill.metadata.name;
    skillActionBusy = key;
    skillPreviewError = '';
    skillUpdatePreview = null;
    try {
      skillUpdatePreview = skill.pendingUpdate
        ? await getStagedSkillUpdate(skillAgentId.trim(), skill.scope, skill.metadata.name)
        : await stageSkillUpdate(skillAgentId.trim(), skill.scope, skill.metadata.name);
      showNotice('Update staged separately. Review the proposed changes before applying it.');
    } catch (error) {
      skillPreviewError = error instanceof Error ? error.message : 'Could not stage the GitHub skill update.';
    } finally {
      skillActionBusy = '';
    }
  }

  async function applySkillUpdate() {
    const preview = skillUpdatePreview;
    if (!preview || !backendAvailable || skillActionBusy) return;
    const key = 'apply-update:' + preview.scope + ':' + preview.agentId + ':' + preview.metadata.name;
    skillActionBusy = key;
    skillPreviewError = '';
    try {
      const agentId = preview.scope === 'agent' ? (preview.agentId ?? skillAgentId.trim()) : skillAgentId.trim();
      const updated = await applyStagedSkillUpdate(agentId, preview.scope, preview.metadata.name, preview.checksum);
      skillUpdatePreview = null;
      await loadSkillData();
      showNotice('Updated ' + updated.metadata.name + '. Review the new instructions before activation.');
    } catch (error) {
      skillPreviewError = error instanceof Error ? error.message : 'Could not apply the staged update.';
    } finally {
      skillActionBusy = '';
    }
  }

  async function discardSkillUpdate() {
    const preview = skillUpdatePreview;
    if (!preview || !backendAvailable || skillActionBusy) return;
    const key = 'discard-update:' + preview.scope + ':' + preview.agentId + ':' + preview.metadata.name;
    skillActionBusy = key;
    skillPreviewError = '';
    try {
      const agentId = preview.scope === 'agent' ? (preview.agentId ?? skillAgentId.trim()) : skillAgentId.trim();
      await discardStagedSkillUpdate(agentId, preview.scope, preview.metadata.name);
      skillUpdatePreview = null;
      await loadSkillData();
      showNotice('Staged update discarded. The installed skill was not changed.');
    } catch (error) {
      skillPreviewError = error instanceof Error ? error.message : 'Could not discard the staged update.';
    } finally {
      skillActionBusy = '';
    }
  }

  function isSkillEnabled(skill: InstalledSkill): boolean {
    if (skill.trust === 'blocked') return false;
    if (skill.scope === 'global') return skillAssignments.globalEnabled?.[skill.metadata.name] ?? true;
    return skillAssignments.localEnabled?.[skill.metadata.name] ?? true;
  }

  async function changeSkillAssignment(skill: InstalledSkill, enabled: boolean) {
    if (!backendAvailable || savingSkill) return;
    const key = skill.scope + ':' + skill.agentId + ':' + skill.metadata.name;
    savingSkill = key;
    skillError = '';
    try {
      if (skill.scope === 'global') {
        await setGlobalSkillEnabled(skillAgentId.trim(), skill.metadata.name, enabled);
      } else {
        await setAgentSkillEnabled(skillAgentId.trim(), skill.metadata.name, enabled);
      }
      await loadSkillData();
      showNotice(enabled ? 'Skill enabled for this agent.' : 'Skill disabled for this agent.');
    } catch (error) {
      skillError = error instanceof Error ? error.message : 'Could not update skill assignment.';
    } finally {
      savingSkill = '';
    }
  }

  async function confirmSkillUninstall(skill: InstalledSkill) {
    if (!backendAvailable || skillActionBusy || skillImportBusy || savingSkill) return;
    const key = skill.scope + ':' + skill.agentId + ':' + skill.metadata.name;
    skillActionBusy = 'uninstall:' + key;
    skillPreviewError = '';
    skillError = '';
    try {
      const agentId = skill.scope === 'agent' ? (skill.agentId ?? '') : '';
      await uninstallSkill(agentId, skill.scope, skill.metadata.name);
      pendingSkillUninstall = '';
      if (skillPreview && skillPreview.scope === skill.scope && skillPreview.agentId === skill.agentId && skillPreview.metadata.name === skill.metadata.name) {
        skillPreview = null;
        loadedSkillInstructions = null;
        skillResources = [];
        selectedSkillResource = null;
      }
      if (skillUpdatePreview && skillUpdatePreview.scope === skill.scope && skillUpdatePreview.agentId === skill.agentId && skillUpdatePreview.metadata.name === skill.metadata.name) {
        skillUpdatePreview = null;
      }
      await loadSkillData();
      showNotice('Uninstalled ' + skill.metadata.name + '. Other skill scopes were left unchanged.');
    } catch (error) {
      skillError = error instanceof Error ? error.message : 'Could not uninstall skill.';
    } finally {
      skillActionBusy = '';
    }
  }

  function canLoadPreviewedSkill(): boolean {
    if (!skillPreview) return false;
    const installed = installedSkills.find((skill) =>
      skill.scope === skillPreview?.scope &&
      skill.agentId === skillPreview?.agentId &&
      skill.metadata.name === skillPreview?.metadata.name
    );
    return !!installed && isSkillEnabled(installed);
  }

  async function previewSkill(skill: InstalledSkill) {
    if (!backendAvailable || skill.trust === 'blocked' || !skillAgentId.trim()) return;
    const key = skill.scope + ':' + skill.agentId + ':' + skill.metadata.name;
    skillActionBusy = key;
    skillPreviewError = '';
    loadedSkillInstructions = null;
    skillResources = [];
    selectedSkillResource = null;
    skillResourcesError = '';
    try {
      skillPreview = await previewSkillInstructions(skillAgentId.trim(), skill.scope, skill.metadata.name);
    } catch (error) {
      skillPreview = null;
      skillPreviewError = error instanceof Error ? error.message : 'Could not preview skill instructions.';
    } finally {
      skillActionBusy = '';
    }
  }

  async function reviewSkill() {
    if (!skillPreview || !backendAvailable || skillActionBusy) return;
    const key = skillPreview.scope + ':' + skillPreview.agentId + ':' + skillPreview.metadata.name;
    skillActionBusy = key;
    skillPreviewError = '';
    try {
      const reviewed = await markSkillReviewed(skillAgentId.trim(), skillPreview.scope, skillPreview.metadata.name, skillPreview.checksum);
      skillPreview = { ...skillPreview, trust: reviewed.trust };
      installedSkills = installedSkills.map((skill) =>
        skill.scope === reviewed.scope && skill.agentId === reviewed.agentId && skill.metadata.name === reviewed.metadata.name
          ? reviewed
          : skill
      );
      showNotice('Skill package marked as reviewed.');
    } catch (error) {
      skillPreviewError = error instanceof Error ? error.message : 'Could not save skill review.';
    } finally {
      skillActionBusy = '';
    }
  }

  async function verifyAndLoadSkill() {
    if (!skillPreview || !backendAvailable || skillActionBusy) return;
    const key = skillPreview.scope + ':' + skillPreview.agentId + ':' + skillPreview.metadata.name;
    skillActionBusy = key;
    skillPreviewError = '';
    try {
      loadedSkillInstructions = await loadSkillInstructions(skillAgentId.trim(), skillPreview.scope, skillPreview.metadata.name);
      skillResources = [];
      selectedSkillResource = null;
      skillResourcesError = '';
      showNotice('Reviewed skill instructions loaded and package integrity verified.');
    } catch (error) {
      skillPreviewError = error instanceof Error ? error.message : 'Could not verify and load skill instructions.';
      if (skillPreviewError.toLowerCase().includes('changed')) {
        skillPreview = { ...skillPreview, trust: 'unreviewed' };
      }
      try {
        installedSkills = await refreshSkills();
      } catch {
        // Keep the current list; the backend error remains visible above.
      }
    } finally {
      skillActionBusy = '';
    }
  }

  async function refreshSkillTrustAfterResourceError() {
    const preview = skillPreview;
    if (!preview) return;
    try {
      installedSkills = await refreshSkills();
      const current = installedSkills.find((skill) =>
        skill.scope === preview.scope &&
        skill.agentId === preview.agentId &&
        skill.metadata.name === preview.metadata.name
      );
      const stillShowingSameSkill = skillPreview &&
        skillPreview.scope === preview.scope &&
        skillPreview.agentId === preview.agentId &&
        skillPreview.metadata.name === preview.metadata.name;
      if (skillPreview && stillShowingSameSkill && (!current || current.trust !== 'reviewed')) {
        skillPreview = { ...skillPreview, trust: current?.trust ?? 'unreviewed' };
        loadedSkillInstructions = null;
        skillResources = [];
        selectedSkillResource = null;
      }
    } catch {
      // Preserve the original resource error if the registry refresh also fails.
    }
  }

  async function loadSkillResources() {
    const preview = skillPreview;
    if (!preview || !loadedSkillInstructions || !backendAvailable || skillResourcesLoading) return;
    skillResourcesLoading = true;
    skillResourcesError = '';
    selectedSkillResource = null;
    try {
      const resources = await listSkillResources(skillAgentId.trim(), preview.scope, preview.metadata.name);
      if (skillPreview &&
        skillPreview.scope === preview.scope &&
        skillPreview.agentId === preview.agentId &&
        skillPreview.metadata.name === preview.metadata.name) {
        skillResources = resources;
      }
    } catch (error) {
      if (skillPreview &&
        skillPreview.scope === preview.scope &&
        skillPreview.agentId === preview.agentId &&
        skillPreview.metadata.name === preview.metadata.name) {
        skillResourcesError = error instanceof Error ? error.message : 'Could not list skill resources.';
        await refreshSkillTrustAfterResourceError();
      }
    } finally {
      skillResourcesLoading = false;
    }
  }

  async function openSkillResource(resource: SkillResource) {
    if (!skillPreview || !loadedSkillInstructions || !backendAvailable || skillActionBusy) return;
    skillActionBusy = 'resource:' + resource.path;
    skillResourcesError = '';
    selectedSkillResource = null;
    try {
      selectedSkillResource = await readSkillResource(skillAgentId.trim(), skillPreview.scope, skillPreview.metadata.name, resource.path);
    } catch (error) {
      skillResourcesError = error instanceof Error ? error.message : 'Could not read skill resource.';
      await refreshSkillTrustAfterResourceError();
    } finally {
      skillActionBusy = '';
    }
  }

  async function loadUsageOverview(window: 'lifetime' | 'daily' | 'monthly' = usageWindow) {
    if (!backendAvailable) return;
    usageLoading = true;
    try {
      usageOverview = await getUsageOverview(window);
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not load usage history.');
    } finally {
      usageLoading = false;
    }
  }

  async function saveRoutingPreference() {
    if (!backendAvailable || routingPreferenceSaving) return;
    routingPreferenceSaving = true;
    try {
      routingPreference = await updateRoutingPreference(routingPreference);
      showNotice('Default routing preference saved.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not save routing preference.');
    } finally { routingPreferenceSaving = false; }
  }

  async function updateConversationRoutingPreference(value: RoutingPreference | '') {
    if (!activeConversationId || !backendAvailable || chatBusy || conversationRoutingPreferenceSaving) return;
    conversationRoutingPreferenceSaving = true;
    try {
      activeConversation = await setConversationRoutingPreference(activeConversationId, value);
      conversations = conversations.map((item) => item.id === activeConversationId ? { ...item, routingPreference: value || undefined } : item);
      showNotice(value ? 'Conversation routing preference saved.' : 'Conversation now inherits the global routing preference.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not update conversation routing preference.');
    } finally { conversationRoutingPreferenceSaving = false; }
  }

  async function saveExecutionPolicy() {
    if (!backendAvailable || policySaving) return;
    policySaving = true;
    try {
      executionPolicy = await updateExecutionPolicy(executionPolicy);
      usageWindow = executionPolicy.budgetWindow;
      showNotice('Execution policy saved.');
      await loadUsageOverview(executionPolicy.budgetWindow);
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not save execution policy.');
    } finally {
      policySaving = false;
    }
  }

  function updatePolicyNumber(key: 'maxRequests' | 'maxTokens', value: string) {
    const parsed = value.trim() === '' ? 0 : Number(value);
    if (!Number.isFinite(parsed) || parsed < 0) return;
    executionPolicy = { ...executionPolicy, [key]: Math.floor(parsed) };
  }

  function updatePreference(key: keyof Appearance, value: boolean) {
    const next: Appearance = {
      compactMode: key === 'compactMode' ? value : compactMode,
      showHints: key === 'showHints' ? value : showHints,
      reduceMotion: key === 'reduceMotion' ? value : reduceMotion
    };

    compactMode = next.compactMode;
    showHints = next.showHints;
    reduceMotion = next.reduceMotion;

    if (backendAvailable) {
      void updateAppearance(next).catch(() => {
        backendAvailable = false;
        backendStatus = 'Preview mode';
        showNotice('The preference changed for this session but could not be saved.');
      });
    }
  }

  onMount(() => {
    let updateCheckTimer: ReturnType<typeof setInterval> | undefined;
    let unsubscribe = () => {};
    let unsubscribeAgent = () => {};
    let unsubscribeIntegrations = () => {};
    let unsubscribeUpdateStatus = () => {};
    let unsubscribeUpdateProgress = () => {};
    try {
      unsubscribe = Events.On('chat:stream', (event) => {
        const payload = event.data as { requestId?: string; chunk?: string };
        if (!payload.requestId || payload.requestId !== activeChatRequestId || !payload.chunk) return;
        chatStreamStarted = true;
        const stickToBottom = !chatTranscript || chatTranscript.scrollHeight - chatTranscript.scrollTop - chatTranscript.clientHeight < 80;
        const messageId = 'stream-' + payload.requestId;
        const existing = chatMessages.find((message) => message.id === messageId);
        if (existing) {
          chatMessages = chatMessages.map((message) => message.id === messageId
            ? { ...message, content: message.content + payload.chunk, streaming: true, incomplete: false }
            : message);
        } else {
          chatMessages = [...chatMessages, {
            id: messageId,
            role: 'assistant',
            content: payload.chunk,
            createdAt: new Date().toISOString(),
            providerId: selectedProviderId,
            modelId: selectedModelId,
            streaming: true
          }];
        }
        if (stickToBottom) {
          void tick().then(() => {
            if (chatTranscript) chatTranscript.scrollTop = chatTranscript.scrollHeight;
          });
        }
      });
      unsubscribeIntegrations = Events.On('integrations:mcp:updated', () => {
        if (activePage === 'agents' && toolPermissionAgentId) void loadToolPermissions();
      });
      unsubscribeUpdateStatus = Events.On('updater:status', (event) => {
        updateStatus = event.data as UpdateStatus;
      });
      unsubscribeUpdateProgress = Events.On('updater:progress', (event) => {
        const payload = event.data as { downloaded?: number; total?: number; bytesPerSecond?: number; etaSeconds?: number };
        updateProgress = { downloaded: payload.downloaded ?? 0, total: payload.total ?? 0, bytesPerSecond: payload.bytesPerSecond ?? 0, etaSeconds: payload.etaSeconds ?? 0 };
      });
      unsubscribeAgent = Events.On('agent:task:stream', (event) => {
        const payload = event.data as { taskId?: string; chunk?: string };
        if (!payload.taskId || payload.taskId !== activeAgentTaskId || !payload.chunk) return;
        agentTaskStream += payload.chunk;
      });
    } catch {
      // Browser preview has no desktop event bridge; the normal backend check handles that mode.
    }
    void loadBackendState();
    // Recheck at a low frequency while the desktop app is running. No model
    // probes or update downloads occur in the background.
    updateCheckTimer = setInterval(() => {
      if (backendAvailable && !updateChecking && !updateInstalling) {
        void checkApplicationUpdates(true);
      }
    }, 6 * 60 * 60 * 1000);
    void confirmUpdateStartup().catch(() => {});
    void getUpdateStatus().then((status) => updateStatus = status).catch(() => {});
    return () => { if (updateCheckTimer) clearInterval(updateCheckTimer); unsubscribe(); unsubscribeAgent(); unsubscribeIntegrations(); unsubscribeUpdateStatus(); unsubscribeUpdateProgress(); for (const source of Object.values(mediaSources)) URL.revokeObjectURL(source); };
  });

  async function checkApplicationUpdates(silent = false) {
    if (!backendAvailable || updateChecking || updateInstalling) return;
    const previousAvailableVersion = updateStatus.state === 'update-available' ? updateStatus.latestVersion : '';
    updateChecking = true;
    updateProgress = { downloaded: 0, total: 0, bytesPerSecond: 0, etaSeconds: 0 };
    try {
      updateStatus = await checkForUpdates();
      if (updateStatus.state === 'update-available' && updateStatus.latestVersion && updateStatus.latestVersion !== previousAvailableVersion) {
        showNotice('Agent Hub ' + updateStatus.latestVersion + ' is available. Review it in Settings → Updates.');
      }
    } catch (error) {
      updateStatus = { ...updateStatus, state: 'error', canInstall: false, message: error instanceof Error ? error.message : 'Update check failed.' };
    } finally {
      updateChecking = false;
    }
  }

  async function installApplicationUpdate() {
    if (!updateStatus.canInstall || updateInstalling) return;
    const confirmed = window.confirm('Download the verified Agent Hub update and close the application to install it? Your Projects, Vaults, conversations, and credentials will be preserved.');
    if (!confirmed) return;
    updateInstalling = true;
    updateProgress = { downloaded: 0, total: updateStatus.packageSize ?? 0, bytesPerSecond: 0, etaSeconds: 0 };
    try {
      updateStatus = await downloadAndInstallUpdate();
    } catch (error) {
      updateStatus = { ...updateStatus, state: 'error', canInstall: false, message: error instanceof Error ? error.message : 'Could not start the update helper.' };
    } finally {
      updateInstalling = false;
    }
  }

  function formatBytes(value: number): string {
    if (!value || value < 0) return '—';
    if (value < 1024 * 1024) return (value / 1024).toFixed(0) + ' KB';
    return (value / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function formatUpdateETA(seconds: number): string {
    if (!seconds || seconds < 0) return 'Calculating time remaining…';
    if (seconds < 60) return seconds + ' sec remaining';
    return Math.floor(seconds / 60) + ' min ' + Math.floor(seconds % 60) + ' sec remaining';
  }

  function showNotice(message: string) {
    notice = message;
    clearTimeout(noticeTimer);
    noticeTimer = setTimeout(() => notice = '', 3600);
  }

  async function openSearch() {
    searchOpen = true;
    await tick();
    searchInput?.focus();
  }

  function navigate(id: PageId) {
    if (activePage !== id) {
      activePage = id;
      isPageLoading = true;
      clearTimeout(loadingTimer);
      loadingTimer = setTimeout(() => isPageLoading = false, 240);
    }
    searchOpen = false;
    searchTerm = '';
  }

  function discardSelectedMediaAssets() {
    // Removing a draft reference must not delete the reusable workspace asset.
    selectedMediaAssets = [];
  }

  function startNewChat() {
    if (chatBusy) return;
    discardSelectedMediaAssets();
    activeConversationId = '';
    activeConversation = null;
    chatProjectId = '';
    chatKnowledgeEnabled = false;
    chatKnowledgeQuery = '';
    chatMessages = [];
    chatError = '';
    composer = '';
    selectedImages = [];
    navigate('chat');
  }

  function addPrompt(value: string) {
    composer = value;
    navigate('chat');
  }

  async function loadWorkspaceMediaAssets() {
    if (!backendAvailable) { workspaceMediaAssets = []; return; }
    try { workspaceMediaAssets = await listMediaAssets(); }
    catch (error) { showNotice(error instanceof Error ? error.message : 'Could not load the workspace media library.'); }
  }

  async function loadProjects() {
    if (!backendAvailable) { projects = []; chatProjects = []; chatProjectId = ''; chatKnowledgeEnabled = false; return; }
    projectsLoading = true;
    projectsError = '';
    try {
      const allProjects = await listProjects(true);
      chatProjects = allProjects.filter((project) => !project.archivedAt);
      projects = allProjects.filter((project) => showArchivedProjects ? !!project.archivedAt : !project.archivedAt);
      if (chatProjectId && !chatProjects.some((project) => project.id === chatProjectId)) {
        chatProjectId = '';
        chatKnowledgeEnabled = false;
      }
    } catch (error) {
      projectsError = error instanceof Error ? error.message : 'Could not load projects.';
    } finally {
      projectsLoading = false;
    }
  }

  function openProjectForm(project?: Project) {
    if (activeProject && project?.id === activeProject.id) {
      activeProject = null;
      projectAssociations = null;
    }
    editingProjectId = project?.id ?? '';
    projectDraft = { name: project?.name ?? '', description: project?.description ?? '' };
    projectsError = '';
    projectFormOpen = true;
  }

  async function saveProjectForm() {
    if (!backendAvailable || projectFormBusy) return;
    projectFormBusy = true;
    projectsError = '';
    try {
      if (editingProjectId) {
        await updateProject(editingProjectId, projectDraft.name, projectDraft.description);
      } else {
        await createProject(projectDraft.name, projectDraft.description);
      }
      projectFormOpen = false;
      await loadProjects();
      if (activeProject && activeProject.id === editingProjectId) {
        activeProject = await getProject(activeProject.id);
      }
      showNotice(editingProjectId ? 'Project updated.' : 'Project created.');
    } catch (error) {
      projectsError = error instanceof Error ? error.message : 'Could not save the project.';
    } finally {
      projectFormBusy = false;
    }
  }

  async function openProject(project: Project) {
    if (!backendAvailable || projectDetailLoading) return;
    projectsError = '';
    activeProject = project;
    projectAssociations = null;
    projectExecutionAssociations = null;
    projectAgentTaskHistory = [];
    projectSwarmRunHistory = [];
    projectDetailLoading = true;
    projectConversationSelection = '';
    projectMediaSelection = '';
    projectAgentTaskSelection = '';
    projectSwarmRunSelection = '';
    try {
      await loadWorkspaceMediaAssets();
      const [associations, executionAssociations, tasks, runs] = await Promise.all([
        getProjectAssociations(project.id),
        getProjectExecutionAssociations(project.id),
        listTaskHistory(100, 0),
        listSwarmRuns(100)
      ]);
      projectAssociations = associations;
      projectExecutionAssociations = executionAssociations;
      projectAgentTaskHistory = tasks;
      projectSwarmRunHistory = runs;
    } catch (error) {
      projectsError = error instanceof Error ? error.message : 'Could not load project details.';
    } finally {
      projectDetailLoading = false;
    }
  }

  async function archiveWorkspaceProject(project: Project) {
    if (!backendAvailable) return;
    try {
      const updated = await archiveProject(project.id);
      if (activeProject?.id === project.id) activeProject = updated;
      await loadProjects();
      showNotice('Project archived. Its conversations and media remain unchanged.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not archive project.');
    }
  }

  async function restoreWorkspaceProject(project: Project) {
    if (!backendAvailable) return;
    try {
      const updated = await restoreProject(project.id);
      if (activeProject?.id === project.id) activeProject = updated;
      await loadProjects();
      showNotice('Project restored.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not restore project.');
    }
  }

  async function permanentlyDeleteProject() {
    if (!activeProject || !activeProject.archivedAt || !backendAvailable) return;
    if (!window.confirm('Permanently delete this archived project? Linked conversations and media files will not be deleted.')) return;
    try {
      await deleteProject(activeProject.id);
      activeProject = null;
      projectAssociations = null;
      await loadProjects();
      showNotice('Project metadata and its links were deleted. Source data was preserved.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not delete project.');
    }
  }

  async function linkConversationToProject() {
    if (!activeProject || !projectConversationSelection || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await addConversationToProject(activeProject.id, projectConversationSelection);
      if (activeConversationId === projectConversationSelection) {
        chatProjectId = activeProject.id;
        chatKnowledgeEnabled = false;
      }
      projectAssociations = await getProjectAssociations(activeProject.id);
      projectConversationSelection = '';
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not link conversation.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  async function unlinkConversationFromProject(conversationId: string) {
    if (!activeProject || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await removeConversationFromProject(activeProject.id, conversationId);
      if (activeConversationId === conversationId && chatProjectId === activeProject.id) {
        chatProjectId = '';
        chatKnowledgeEnabled = false;
      }
      projectAssociations = await getProjectAssociations(activeProject.id);
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not remove conversation link.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  async function linkMediaAssetToProject() {
    if (!activeProject || !projectMediaSelection || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await addMediaAssetToProject(activeProject.id, projectMediaSelection);
      projectAssociations = await getProjectAssociations(activeProject.id);
      projectMediaSelection = '';
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not link media asset.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  async function unlinkMediaAssetFromProject(assetId: string) {
    if (!activeProject || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await removeMediaAssetFromProject(activeProject.id, assetId);
      projectAssociations = await getProjectAssociations(activeProject.id);
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not remove media link.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  async function linkAgentTaskToProject() {
    if (!activeProject || activeProject.archivedAt || !projectAgentTaskSelection || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await addAgentTaskToProject(activeProject.id, projectAgentTaskSelection);
      projectExecutionAssociations = await getProjectExecutionAssociations(activeProject.id);
      projectAgentTaskSelection = '';
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not link Agent Task.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  async function unlinkAgentTaskFromProject(taskId: string) {
    if (!activeProject || activeProject.archivedAt || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await removeAgentTaskFromProject(activeProject.id, taskId);
      projectExecutionAssociations = await getProjectExecutionAssociations(activeProject.id);
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not remove Agent Task link.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  async function linkSwarmRunToProject() {
    if (!activeProject || activeProject.archivedAt || !projectSwarmRunSelection || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await addSwarmRunToProject(activeProject.id, projectSwarmRunSelection);
      projectExecutionAssociations = await getProjectExecutionAssociations(activeProject.id);
      projectSwarmRunSelection = '';
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not link Swarm Run.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  async function unlinkSwarmRunFromProject(runId: string) {
    if (!activeProject || activeProject.archivedAt || projectAssociationBusy) return;
    projectAssociationBusy = true;
    try {
      await removeSwarmRunFromProject(activeProject.id, runId);
      projectExecutionAssociations = await getProjectExecutionAssociations(activeProject.id);
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not remove Swarm Run link.');
    } finally {
      projectAssociationBusy = false;
    }
  }

  function openProjectAgentTask(taskId: string) {
    activeProject = null;
    navigate('agents');
    void openTaskHistory(taskId);
  }

  function openProjectSwarmRun(runId: string) {
    activeProject = null;
    focusedSwarmRunId = runId;
    navigate('swarms');
  }

  async function loadConversations() {
    if (!backendAvailable) return;
    try {
      conversations = await listConversations();
      if (!activeConversationId && conversations.length) {
        await openConversation(conversations[0].id);
      }
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not restore local conversations.');
    }
  }

  async function renameSavedConversation(id: string, currentTitle: string) {
    if (!backendAvailable || chatBusy) return;
    const proposed = window.prompt('Rename conversation', currentTitle);
    if (proposed === null || !proposed.trim()) return;
    try {
      const updated = await renameConversation(id, proposed.trim());
      conversations = conversations.map((item) => item.id === id ? { ...item, title: updated.title, updatedAt: updated.updatedAt } : item);
      if (activeConversationId === id && activeConversation) activeConversation = { ...activeConversation, title: updated.title, updatedAt: updated.updatedAt };
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not rename conversation.');
    }
  }

  async function deleteSavedConversation(id: string, title: string) {
    if (!backendAvailable || chatBusy || !window.confirm('Delete "' + title + '" and its saved messages? This cannot be undone.')) return;
    try {
      await deleteConversation(id);
      conversations = conversations.filter((item) => item.id !== id);
      if (activeConversationId === id) {
        activeConversationId = '';
        activeConversation = null;
        chatMessages = [];
        chatProjectId = '';
        chatKnowledgeEnabled = false;
        chatKnowledgeQuery = '';
        composer = '';
      }
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not delete conversation.');
    }
  }

  async function openConversation(id: string) {
    if (!backendAvailable || chatBusy) return;
    try {
      const [conversation, projectContextId] = await Promise.all([getConversation(id), getConversationProjectContext(id)]);
      discardSelectedMediaAssets();
      activeConversation = conversation;
      activeConversationId = conversation.id;
      chatProjectId = projectContextId;
      chatKnowledgeEnabled = false;
      chatKnowledgeQuery = '';
      chatMessages = conversation.messages;
      void hydrateConversationMedia(conversation.messages);
      selectedImages = [];
      chatError = '';
      if (selectedProviderId !== '__auto__') {
        if (conversation.providerId) selectedProviderId = conversation.providerId;
        if (conversation.modelId) selectedModelId = conversation.modelId;
      }
      navigate('chat');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not open conversation.');
    }
  }

  async function updateChatProjectContext(nextProjectId: string) {
    const next = nextProjectId.trim();
    const previous = chatProjectId;
    const previousKnowledgeEnabled = chatKnowledgeEnabled;
    const previousKnowledgeQuery = chatKnowledgeQuery;
    chatProjectId = next;
    if (next !== previous) {
      chatKnowledgeEnabled = false;
      chatKnowledgeQuery = '';
    }
    if (!activeConversationId) return;
    try {
      await setConversationProjectContext(next, activeConversationId);
      showNotice(next ? 'Conversation Project context saved.' : 'Conversation Project context cleared.');
    } catch (error) {
      chatProjectId = previous;
      chatKnowledgeEnabled = previousKnowledgeEnabled;
      chatKnowledgeQuery = previousKnowledgeQuery;
      showNotice(error instanceof Error ? error.message : 'Could not save the conversation Project context.');
    }
  }

  async function removeActiveConversation() {
    if (!activeConversationId || chatBusy) return;
    if (!window.confirm('Delete this conversation and its local message history?')) return;
    try {
      await deleteConversation(activeConversationId);
      activeConversationId = '';
      activeConversation = null;
      chatProjectId = '';
      chatKnowledgeEnabled = false;
      chatMessages = [];
      selectedImages = [];
      discardSelectedMediaAssets();
      conversations = await listConversations();
      showNotice('Conversation deleted from this device.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not delete conversation.');
    }
  }

  async function stopChat() {
    if (!activeChatRequestId) return;
    try {
      const requested = await cancelChatMessage(activeChatRequestId);
      showNotice(requested
        ? 'Cancellation requested. The provider may still process the request.'
        : 'The request has already completed.');
    } catch (error) {
      showNotice(error instanceof Error ? error.message : 'Could not cancel the chat request.');
    }
  }


  $: selectedImageCapabilityDetails = (providerModelsById[selectedProviderId] ?? [])
    .find((model) => model.ref.id === selectedModelId)
    ?.capabilityDetails?.filter((detail) =>
      detail.operation === 'image-understanding' &&
      detail.direction === 'input' &&
      detail.modality === 'image'
    ) ?? [];
  $: imageAttachmentEnabled = selectedProviderId === '__auto__' ||
    (selectedImageCapabilityDetails.some((detail) => detail.verification === 'declared' || detail.verification === 'verified') &&
      !selectedImageCapabilityDetails.some((detail) => detail.verification === 'unsupported' || detail.verification === 'stale'));
  $: imageAttachmentCaption = !imageAttachmentEnabled
    ? 'Local history · Select a model declaring image input to attach images'
    : selectedProviderId === '__auto__'
      ? 'Local history · Auto will select a model with declared or verified image input'
      : 'Local history · Image input enabled for this model · Live provider streaming';

  function modelDeclaresAudioInput(model: ProviderModel): boolean {
    const details = model.capabilityDetails?.filter((detail) =>
      detail.operation === 'audio-understanding' && detail.direction === 'input' && detail.modality === 'audio'
    ) ?? [];
    return details.some((detail) => detail.verification === 'declared' || detail.verification === 'verified') &&
      !details.some((detail) => detail.verification === 'unsupported' || detail.verification === 'stale');
  }

  function providerSupportsAudioTransport(provider: ProviderInfo | undefined, mimeType: string): boolean {
    if (!provider || !provider.enabled || provider.kind !== 'openai-compatible') return false;
    return ['audio/wav', 'audio/wave', 'audio/x-wav', 'audio/mpeg'].includes(mimeType.toLowerCase());
  }

  function modelSupportsAudio(provider: ProviderInfo | undefined, model: ProviderModel | undefined, mimeType: string): boolean {
    return providerSupportsAudioTransport(provider, mimeType) && !!model && modelDeclaresAudioInput(model);
  }

  function autoSupportsAudio(mimeType: string): boolean {
    return providers.some((provider) =>
      providerSupportsAudioTransport(provider, mimeType) &&
      (providerModelsById[provider.id] ?? []).some((model) => modelSupportsAudio(provider, model, mimeType))
    );
  }

  $: selectedAudioProvider = providers.find((provider) => provider.id === selectedProviderId);
  $: selectedAudioModel = (providerModelsById[selectedProviderId] ?? []).find((model) => model.ref.id === selectedModelId);
  $: audioAttachmentEnabled = selectedProviderId === '__auto__'
    ? autoSupportsAudio('audio/wav') || autoSupportsAudio('audio/mpeg')
    : modelSupportsAudio(selectedAudioProvider, selectedAudioModel, 'audio/wav') ||
      modelSupportsAudio(selectedAudioProvider, selectedAudioModel, 'audio/mpeg');
  $: audioAttachmentCaption = selectedProviderId === '__auto__'
    ? (audioAttachmentEnabled ? 'Auto will select a model and adapter that support the original WAV/MP3 format' : 'No configured model and adapter currently declare WAV/MP3 audio input')
    : (audioAttachmentEnabled ? 'Selected model and adapter support WAV/MP3 audio input' : 'Select an OpenAI-compatible model that declares audio input');
  
  function detectAudioMIME(data: ArrayBuffer): string {
    const bytes = new Uint8Array(data);
    if (bytes.length >= 12 &&
      bytes[0] === 0x52 && bytes[1] === 0x49 && bytes[2] === 0x46 && bytes[3] === 0x46 &&
      bytes[8] === 0x57 && bytes[9] === 0x41 && bytes[10] === 0x56 && bytes[11] === 0x45) return 'audio/wav';
    const hasID3 = bytes.length >= 10 && bytes[0] === 0x49 && bytes[1] === 0x44 && bytes[2] === 0x33;
    const hasMPEGFrame = bytes.length >= 2 && bytes[0] === 0xff && (bytes[1] & 0xe0) === 0xe0;
    if (hasID3 || hasMPEGFrame) return 'audio/mpeg';
    throw new Error('Unsupported audio file. Select a valid WAV or MP3 file; file extensions alone are not accepted.');
  }

  function arrayBufferToBase64(data: ArrayBuffer): string {
    const bytes = new Uint8Array(data);
    let binary = '';
    const chunkSize = 0x8000;
    for (let offset = 0; offset < bytes.length; offset += chunkSize) {
      binary += String.fromCharCode(...bytes.subarray(offset, Math.min(offset + chunkSize, bytes.length)));
    }
    return btoa(binary);
  }

  function createMediaObjectURL(base64Data: string, mimeType: string): string {
    const binary = atob(base64Data);
    const bytes = new Uint8Array(binary.length);
    for (let index = 0; index < binary.length; index++) bytes[index] = binary.charCodeAt(index);
    const blob = new Blob([bytes.buffer as ArrayBuffer], { type: mimeType });
    return URL.createObjectURL(blob);
  }

  async function hydrateConversationMedia(messages: ConversationMessage[]) {
    const references = messages.flatMap((message) => message.mediaAssets ?? []);
    for (const asset of references) {
      if (mediaSources[asset.id]) continue;
      try {
        const stored = await getMediaAssetContent(asset.id);
        const source = createMediaObjectURL(stored.data, stored.asset.mimeType || asset.mimeType);
        mediaSources = { ...mediaSources, [asset.id]: source };
      } catch {
        // A missing local asset should not prevent the rest of the conversation from loading.
      }
    }
  }

  async function handleAudioSelection(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    if (!files.length) return;
    if (!audioAttachmentEnabled) {
      chatError = 'Choose Auto routing with a compatible audio model, or select a model and adapter that explicitly support audio input.';
      return;
    }
    if (selectedMediaAssets.length + files.length > 4) {
      chatError = 'Attach no more than 4 audio or video files per message.';
      return;
    }
    const alreadySelectedBytes = selectedMediaAssets.filter((item) => item.asset.kind === 'audio').reduce((total, item) => total + item.asset.sizeBytes, 0);
    const incomingBytes = files.reduce((total, file) => total + file.size, 0);
    if (alreadySelectedBytes + incomingBytes > 25 * 1024 * 1024) {
      chatError = 'Combined audio attachment size must be 25 MiB or smaller.';
      return;
    }
    imageReadBusy = true;
    chatError = '';
    const imported: { asset: MediaAssetReference; previewURL: string }[] = [];
    try {
      for (const file of files) {
        if (file.size <= 0 || file.size > 25 * 1024 * 1024) {
          throw new Error('Each audio file must be between 1 byte and 25 MiB.');
        }
        const data = await file.arrayBuffer();
        const mimeType = detectAudioMIME(data);
        const providerCanSend = selectedProviderId === '__auto__'
          ? autoSupportsAudio(mimeType)
          : modelSupportsAudio(selectedAudioProvider, selectedAudioModel, mimeType);
        if (!providerCanSend) {
          throw new Error('The selected routing option has no model and provider adapter supporting ' + mimeType + '. Choose another model or Auto routing.');
        }
        const asset = await importMediaAsset(file.name.slice(0, 180), mimeType, 'audio', arrayBufferToBase64(data));
        const previewURL = URL.createObjectURL(file);
        imported.push({ asset, previewURL });
      }
      selectedMediaAssets = [...selectedMediaAssets, ...imported];
      for (const item of imported) mediaSources = { ...mediaSources, [item.asset.id]: item.previewURL };
      await loadWorkspaceMediaAssets();
    } catch (error) {
      for (const item of imported) {
        URL.revokeObjectURL(item.previewURL);
        void deleteMediaAsset(item.asset.id).catch(() => {});
      }
      chatError = error instanceof Error ? error.message : 'Could not attach the selected audio files.';
    } finally {
      imageReadBusy = false;
    }
  }

  function removeSelectedMedia(id: string) {
    // The workspace library owns the asset; this only removes it from the current draft.
    selectedMediaAssets = selectedMediaAssets.filter((entry) => entry.asset.id !== id);
  }

  function detectVideoMIME(data: ArrayBuffer): string {
    const bytes = new Uint8Array(data);
    if (bytes.length >= 12 && bytes[4] === 0x66 && bytes[5] === 0x74 && bytes[6] === 0x79 && bytes[7] === 0x70) {
      if (bytes[8] === 0x71 && bytes[9] === 0x74 && bytes[10] === 0x20 && bytes[11] === 0x20) return 'video/quicktime';
      return 'video/mp4';
    }
    if (bytes.length >= 4 && bytes[0] === 0x1a && bytes[1] === 0x45 && bytes[2] === 0xdf && bytes[3] === 0xa3) return 'video/webm';
    if (bytes.length >= 12 && bytes[0] === 0x52 && bytes[1] === 0x49 && bytes[2] === 0x46 && bytes[3] === 0x46 &&
      bytes[8] === 0x41 && bytes[9] === 0x56 && bytes[10] === 0x49 && bytes[11] === 0x20) return 'video/x-msvideo';
    throw new Error('Unsupported video file. Select a valid MP4, MOV, WebM, or AVI file; file extensions alone are not accepted.');
  }

  async function handleVideoSelection(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    if (!files.length) return;
    if (selectedMediaAssets.length + files.length > 4) {
      chatError = 'Attach no more than 4 audio or video files per message.';
      return;
    }
    const currentVideoBytes = selectedMediaAssets.filter((item) => item.asset.kind === 'video').reduce((total, item) => total + item.asset.sizeBytes, 0);
    const incomingBytes = files.reduce((total, file) => total + file.size, 0);
    if (currentVideoBytes + incomingBytes > 25 * 1024 * 1024) {
      chatError = 'Combined video attachment size must be 25 MiB or smaller.';
      return;
    }
    imageReadBusy = true;
    chatError = '';
    const imported: { asset: MediaAssetReference; previewURL: string }[] = [];
    try {
      for (const file of files) {
        if (file.size <= 0 || file.size > 25 * 1024 * 1024) throw new Error('Each video file must be between 1 byte and 25 MiB.');
        const data = await file.arrayBuffer();
        const mimeType = detectVideoMIME(data);
        const asset = await importMediaAsset(file.name.slice(0, 180), mimeType, 'video', arrayBufferToBase64(data));
        const previewURL = URL.createObjectURL(new Blob([data], { type: mimeType }));
        imported.push({ asset, previewURL });
      }
      selectedMediaAssets = [...selectedMediaAssets, ...imported];
      for (const item of imported) mediaSources = { ...mediaSources, [item.asset.id]: item.previewURL };
      await loadWorkspaceMediaAssets();
    } catch (error) {
      for (const item of imported) {
        URL.revokeObjectURL(item.previewURL);
        void deleteMediaAsset(item.asset.id).catch(() => {});
      }
      chatError = error instanceof Error ? error.message : 'Could not attach the selected video files.';
    } finally {
      imageReadBusy = false;
    }
  }

  async function addWorkspaceMediaAsset(asset: MediaAssetReference) {
    if (selectedMediaAssets.some((item) => item.asset.id === asset.id)) return;
    if (selectedMediaAssets.length >= 4) { chatError = 'Attach no more than 4 audio or video files per message.'; return; }
    const sameKind = selectedMediaAssets.filter((item) => item.asset.kind === asset.kind);
    if (sameKind.reduce((total, item) => total + item.asset.sizeBytes, 0) + asset.sizeBytes > 25 * 1024 * 1024) {
      chatError = 'The selected media would exceed the 25 MiB per-kind attachment limit.'; return;
    }
    if (asset.kind === 'audio') {
      const canSend = selectedProviderId === '__auto__' ? autoSupportsAudio(asset.mimeType) : modelSupportsAudio(selectedAudioProvider, selectedAudioModel, asset.mimeType);
      if (!canSend) { chatError = 'The current model and adapter cannot send this audio format. It remains available in the workspace library.'; return; }
    }
    imageReadBusy = true;
    try {
      const stored = await getMediaAssetContent(asset.id);
      const previewURL = mediaSources[asset.id] || createMediaObjectURL(stored.data, stored.asset.mimeType || asset.mimeType);
      mediaSources = { ...mediaSources, [asset.id]: previewURL };
      selectedMediaAssets = [...selectedMediaAssets, { asset, previewURL }];
      chatError = '';
    } catch (error) {
      chatError = error instanceof Error ? error.message : 'Could not load the selected workspace media asset.';
    } finally { imageReadBusy = false; }
  }

  async function handleImageSelection(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    if (!files.length) return;
    if (!imageAttachmentEnabled) {
      chatError = 'Select a model with an explicit image-understanding capability declaration before attaching images.';
      return;
    }
    if (selectedImages.length + files.length > 4) {
      chatError = 'Attach no more than 4 images per message.';
      return;
    }
    imageReadBusy = true;
    chatError = '';
    try {
      const next = [...selectedImages];
      for (const file of files) {
        if (!['image/png', 'image/jpeg', 'image/webp', 'image/gif'].includes(file.type)) {
          throw new Error('Only PNG, JPEG, WebP, and GIF images are supported.');
        }
        if (file.size <= 0 || file.size > 5 * 1024 * 1024) {
          throw new Error('Each image must be between 1 byte and 5 MB.');
        }
        const currentBytes = next.reduce((total, item) => total + Math.max(0, Math.floor((item.dataUrl.length - item.dataUrl.indexOf(',') - 1) * 3 / 4)), 0);
        if (currentBytes + file.size > 10 * 1024 * 1024) {
          throw new Error('Combined image size must be 10 MB or smaller.');
        }
        const dataUrl = await new Promise<string>((resolve, reject) => {
          const reader = new FileReader();
          reader.onload = () => typeof reader.result === 'string' ? resolve(reader.result) : reject(new Error('Could not read image file.'));
          reader.onerror = () => reject(new Error('Could not read image file.'));
          reader.readAsDataURL(file);
        });
        next.push({ name: file.name.slice(0, 180), mimeType: file.type, dataUrl });
      }
      selectedImages = next;
    } catch (error) {
      chatError = error instanceof Error ? error.message : 'Could not attach the selected images.';
    } finally {
      imageReadBusy = false;
    }
  }

  function removeSelectedImage(index: number) {
    selectedImages = selectedImages.filter((_, itemIndex) => itemIndex !== index);
  }

  async function submitDraft() {
    const value = composer.trim();
    if ((!value && selectedImages.length === 0 && selectedMediaAssets.length === 0) || chatBusy || imageReadBusy) return;
    if (selectedMediaAssets.some((item) => item.asset.kind === 'video')) {
      chatError = 'Video files are stored and playable locally, but no configured provider adapter currently supports native video transport. Remove video attachments before sending this message.';
      return;
    }
    if (!backendAvailable) {
      chatError = 'The desktop backend is unavailable. Chat cannot run in browser preview mode.';
      return;
    }
    const automaticRouting = selectedProviderId === '__auto__';
    if (!automaticRouting && (!selectedProviderId || !selectedModelId)) {
      chatError = 'Choose Auto routing, or select a provider and text model before sending.';
      return;
    }
    const requestProviderId = automaticRouting ? '' : selectedProviderId;
    const requestModelId = automaticRouting ? '' : selectedModelId;
    const requestAttachments = [...selectedImages];
    const requestMediaAssets = selectedMediaAssets.map((item) => item.asset);
    if (chatKnowledgeEnabled && (!chatProjectId || !chatKnowledgeQuery.trim())) {
      chatError = 'Choose a Project and enter a Knowledge search query, or turn off Knowledge context.';
      return;
    }
    const requestKnowledgeProjectId = chatKnowledgeEnabled ? chatProjectId : '';
    const requestKnowledgeQuery = chatKnowledgeEnabled ? chatKnowledgeQuery.trim() : '';
    const requestId = crypto.randomUUID();
    const hasImages = requestAttachments.length > 0;
    const hasMedia = requestMediaAssets.length > 0;
    const sendRequest = (consent: boolean, pinnedProviderId = '', pinnedModelId = '') => {
      const providerId = automaticRouting ? '' : requestProviderId;
      const modelId = automaticRouting ? '' : requestModelId;
      if (chatKnowledgeEnabled) {
        return sendChatMessageWithKnowledge(requestId, activeConversationId, providerId, modelId, value, requestAttachments, requestMediaAssets, consent, pinnedProviderId, pinnedModelId, requestKnowledgeProjectId, requestKnowledgeQuery);
      }
      if (hasImages && hasMedia) {
        return automaticRouting
          ? sendAutoChatMessageWithAttachmentsAndMediaAssets(requestId, activeConversationId, pinnedProviderId, pinnedModelId, value, requestAttachments, requestMediaAssets, consent)
          : sendChatMessageWithAttachmentsAndMediaAssets(requestId, activeConversationId, providerId, modelId, value, requestAttachments, requestMediaAssets, consent);
      }
      if (hasImages) {
        return automaticRouting
          ? sendAutoChatMessageWithAttachments(requestId, activeConversationId, pinnedProviderId, pinnedModelId, value, requestAttachments, consent)
          : sendChatMessageWithAttachments(requestId, activeConversationId, providerId, modelId, value, requestAttachments, consent);
      }
      if (hasMedia) {
        return automaticRouting
          ? sendAutoChatMessageWithMediaAssets(requestId, activeConversationId, pinnedProviderId, pinnedModelId, value, requestMediaAssets, consent)
          : sendChatMessageWithMediaAssets(requestId, activeConversationId, providerId, modelId, value, requestMediaAssets, consent);
      }
      return automaticRouting
        ? sendAutoChatMessage(requestId, activeConversationId, pinnedProviderId, pinnedModelId, value, consent)
        : sendChatMessage(requestId, activeConversationId, providerId, modelId, value, consent);
    };
    chatBusy = true;
    chatStreamStarted = false;
    chatError = '';
    activeChatRequestId = requestId;
    const previousMessages = chatMessages;
    const pendingUserMessage: ConversationMessage = {
      id: 'pending-' + requestId,
      role: 'user',
      content: value,
      attachments: requestAttachments,
      mediaAssets: requestMediaAssets,
      createdAt: new Date().toISOString()
    };
    chatMessages = [...previousMessages, pendingUserMessage];
    try {
      let result = await sendRequest(false);
      if (result.status === 'approval_required') {
        chatMessages = previousMessages;
        const chosenProviderId = result.selectedProviderId || requestProviderId;
        const chosenModelId = result.selectedModelId || requestModelId;
        const provider = providers.find((item) => item.id === chosenProviderId);
        const routeDescription = automaticRouting
          ? 'Auto routing selected ' + ((provider?.name ?? chosenProviderId) || 'a provider') + ' · ' + (chosenModelId || 'a compatible model')
          : (provider?.name ?? chosenProviderId) + ' using ' + chosenModelId;
        const approved = window.confirm(
          'This message' + (chatKnowledgeEnabled ? ', matching Project Knowledge excerpts, and conversation context' : ' and conversation context') + ' will be sent to ' + routeDescription +
          '. Pricing or provider data handling may be unknown. The request may consume quota or incur charges. Continue?'
        );
        if (!approved) return;
        chatMessages = [...previousMessages, pendingUserMessage];
        // Bind approval to the exact provider/model presented in the confirmation.
        result = await sendRequest(true, chosenProviderId, chosenModelId);
      }
      if (result.status !== 'generated') {
        if (result.partialText) {
          const messageId = 'stream-' + requestId;
          const existing = chatMessages.some((message) => message.id === messageId);
          if (existing) {
            chatMessages = chatMessages.map((message) => message.id === messageId
              ? { ...message, content: result.partialText ?? message.content, streaming: false, incomplete: true }
              : message);
          } else {
            chatMessages = [...chatMessages, {
              id: messageId, role: 'assistant', content: result.partialText,
              createdAt: new Date().toISOString(),
              providerId: result.selectedProviderId || (automaticRouting ? undefined : selectedProviderId),
              modelId: result.selectedModelId || (automaticRouting ? undefined : selectedModelId),
              incomplete: true
            }];
          }
        }
        chatError = result.message || 'The request was not executed.';
        return;
      }
      activeConversation = result.conversation;
      activeConversationId = result.conversation.id;
      if (chatProjectId) {
        try {
          await setConversationProjectContext(chatProjectId, result.conversation.id);
        } catch (error) {
          chatError = 'The message was saved, but its Project context could not be saved: ' + (error instanceof Error ? error.message : 'unknown error');
        }
      }
      chatMessages = result.conversation.messages;
      void hydrateConversationMedia(result.conversation.messages);
      composer = '';
      selectedImages = [];
      selectedMediaAssets = [];
      conversations = await listConversations();
    } catch (error) {
      chatMessages = chatMessages.map((message) => message.id === 'stream-' + requestId
        ? { ...message, streaming: false, incomplete: true }
        : message);
      chatError = error instanceof Error ? error.message : 'The chat request failed.';
    } finally {
      chatBusy = false;
      chatStreamStarted = false;
      activeChatRequestId = '';
      chatKnowledgeEnabled = false;
    }
  }

  function handleGlobalKeydown(event: KeyboardEvent) {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      void openSearch();
    }
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'n') {
      event.preventDefault();
      startNewChat();
    }
    if (event.key === 'Escape') {
      searchOpen = false;
    }
  }
</script>

<svelte:window onkeydown={handleGlobalKeydown} />

<div class:collapsed={sidebarCollapsed} class:compact={compactMode} class:reduce-motion={reduceMotion} class:hints-hidden={!showHints} class="app-shell">
  <aside class="sidebar" aria-label="Primary navigation">
    <div class="brand-row">
      <div class="brand-mark"><img src="/agenthub-icon.png" alt="" /></div>
      {#if !sidebarCollapsed}
        <div class="brand-copy">
          <strong>agent<span>hub</span></strong>
          <small>ONE WORKSPACE</small>
        </div>
      {/if}
      <button class="icon-button sidebar-toggle" aria-label={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'} onclick={() => sidebarCollapsed = !sidebarCollapsed}>
        {#if sidebarCollapsed}<PanelLeftOpen size={17} />{:else}<PanelLeftClose size={17} />{/if}
      </button>
    </div>

    <div class="workspace-switch" aria-label="Current workspace">
      <span class="workspace-avatar">A</span>
      {#if !sidebarCollapsed}
        <span class="workspace-copy"><strong>Personal workspace</strong><small>Local workspace</small></span>
      {/if}
    </div>

    <button class="new-chat-button" onclick={startNewChat} aria-label="Start a new chat" disabled={chatBusy}>
      <Plus size={17} />
      {#if !sidebarCollapsed}<span>New chat</span><kbd>Ctrl N</kbd>{/if}
    </button>

    <nav class="navigation">
      {#each navGroups as group}
        <div class="nav-group">
          {#if !sidebarCollapsed}<div class="nav-group-label">{group.label}</div>{/if}
          {#each group.items as item}
            {@const Icon = item.icon}
            <button class:active={activePage === item.id} class="nav-item" aria-current={activePage === item.id ? 'page' : undefined} onclick={() => navigate(item.id)} title={sidebarCollapsed ? item.label : undefined}>
              <Icon size={18} strokeWidth={1.8} />
              {#if !sidebarCollapsed}
                <span>{item.label}</span>
                {#if item.id === 'swarms'}<span class="nav-preview">NEW</span>{/if}
              {/if}
            </button>
          {/each}
        </div>
      {/each}
    </nav>

    {#if !sidebarCollapsed}
      <section class="sidebar-chat-history" aria-label="Saved chats">
        <div class="sidebar-chat-heading">CHATS <span>{conversations.length}</span></div>
        {#if conversations.length === 0}
          <p class="sidebar-chat-empty">Saved conversations will appear here.</p>
        {:else}
          {#each conversations as conversation (conversation.id)}
            <div class:active={activeConversationId === conversation.id} class="sidebar-chat-row">
              <button class="sidebar-chat-open" title={conversation.title} onclick={() => void openConversation(conversation.id)}>{conversation.title}</button>
              <button class="sidebar-chat-action" aria-label="Rename {conversation.title}" title="Rename" disabled={chatBusy} onclick={() => void renameSavedConversation(conversation.id, conversation.title)}>R</button>
              <button class="sidebar-chat-action danger" aria-label="Delete {conversation.title}" title="Delete" disabled={chatBusy} onclick={() => void deleteSavedConversation(conversation.id, conversation.title)}>×</button>
            </div>
          {/each}
        {/if}
      </section>
    {/if}

    <div class="sidebar-bottom">
      {#if !sidebarCollapsed}
        <div class="local-status">
          <span class:muted={!backendAvailable} class="status-dot"></span>
          <span><strong>Local workspace</strong><small>{backendStatus}</small></span>
        </div>
      {/if}
      <div class="profile-row">
        <div class="profile-avatar">XB</div>
        {#if !sidebarCollapsed}
          <div class="profile-copy"><strong>Local profile</strong><small>This device</small></div>
        {/if}
      </div>
    </div>
  </aside>

  <main class="main-area">
    <header class="topbar">
      <div class="breadcrumb">
        <span>Workspace</span><ChevronRight size={14} /><strong>{activeTitle}</strong>
      </div>
      <div class="topbar-actions">
        <button class="search-trigger" onclick={() => void openSearch()}>
          <Search size={15} /><span>Search anything</span><kbd>Ctrl K</kbd>
        </button>
        <button class="icon-button topbar-icon" aria-label="Open activity" title="Open activity" onclick={() => navigate('activity')}><Activity size={17} /></button>
        <button class="icon-button topbar-icon" aria-label="Help" title="Help" onclick={() => helpOpen = true}><CircleHelp size={17} /></button>
      </div>
    </header>

    <div class="page-scroll">
      {#if isPageLoading}
        {#if activePage === 'chat'}
          <section class="chat-page skeleton-page" aria-label="Loading chat workspace" aria-busy="true">
            <div class="welcome-block">
              <div class="skeleton skeleton-line skeleton-eyebrow"></div>
              <div class="skeleton skeleton-line skeleton-welcome-title"></div>
              <div class="skeleton skeleton-line skeleton-welcome-copy"></div>
            </div>
            <div class="chat-panel skeleton-chat-panel">
              <div class="chat-panel-header">
                <div class="skeleton-stack"><div class="skeleton skeleton-line skeleton-label"></div><div class="skeleton skeleton-line skeleton-subtitle"></div></div>
                <div class="skeleton-row"><div class="skeleton skeleton-chip"></div><div class="skeleton skeleton-chip"></div></div>
              </div>
              <div class="skeleton-prompt">
                <div class="skeleton skeleton-circle"></div>
                <div class="skeleton skeleton-line skeleton-prompt-title"></div>
                <div class="skeleton skeleton-line skeleton-prompt-copy"></div>
                <div class="skeleton-suggestion-grid">
                  {#each [1, 2, 3, 4] as item}<div class="skeleton-suggestion"><div class="skeleton skeleton-icon"></div><div class="skeleton-stack"><div class="skeleton skeleton-line skeleton-card-title"></div><div class="skeleton skeleton-line skeleton-card-copy"></div></div></div>{/each}
                </div>
              </div>
              <div class="skeleton-composer"><div class="skeleton skeleton-line skeleton-composer-line"></div><div class="skeleton-composer-footer"><div class="skeleton skeleton-chip"></div><div class="skeleton skeleton-send"></div></div></div>
            </div>
          </section>
        {:else}
          <section class="content-page skeleton-page" aria-label="Loading workspace page" aria-busy="true">
            <div class="page-heading-row">
              <div class="skeleton-stack"><div class="skeleton skeleton-line skeleton-eyebrow"></div><div class="skeleton skeleton-line skeleton-page-title"></div><div class="skeleton skeleton-line skeleton-page-copy"></div></div>
              <div class="skeleton skeleton-action"></div>
            </div>
            <div class="skeleton-toolbar"><div class="skeleton skeleton-line skeleton-toolbar-label"></div><div class="skeleton skeleton-action-small"></div></div>
            <div class="skeleton-content-grid">
              {#each [1, 2, 3, 4] as item}
                <div class="skeleton-content-card"><div class="skeleton skeleton-icon"></div><div class="skeleton skeleton-line skeleton-card-title"></div><div class="skeleton skeleton-line skeleton-card-copy"></div><div class="skeleton skeleton-line skeleton-card-copy-short"></div></div>
              {/each}
            </div>
            <div class="skeleton skeleton-info"></div>
          </section>
        {/if}
      {:else if activePage === 'chat'}
        <section class="chat-page">
          <div class="welcome-block">
            <div class="eyebrow"><span></span> LOCAL-FIRST CHAT</div>
            <h1>Work with <em>your chosen model.</em></h1>
            <p>Conversations are saved on this device. Only the selected provider receives the context needed for a request.</p>
          </div>

          {#if conversations.length}
            <div class="chat-history-bar">
              <span>RECENT CONVERSATIONS</span>
              {#each conversations.slice(0, 20) as conversation}
                <button class:active={activeConversationId === conversation.id} title={conversation.title} onclick={() => void openConversation(conversation.id)}>{conversation.title}</button>
              {/each}
            </div>
          {/if}

          <div class="chat-panel">
            <div class="chat-panel-header">
              <div class="conversation-label">
                <span class="panel-kicker">{activeConversation ? 'SAVED CONVERSATION' : 'NEW CONVERSATION'}</span>
                <strong>{activeConversation?.title ?? 'General workspace'}</strong>
              </div>
              <div class="chat-controls chat-model-controls">
                <label><span>PROVIDER</span><select bind:value={selectedProviderId} disabled={chatBusy} onchange={() => { selectedModelId = selectedProviderId === '__auto__' ? '' : (selectedProviderModels[0]?.ref.id ?? ''); }}>
                  <option value="__auto__">Auto · {routingPreference}</option>
                  <option value="">Select provider</option>
                  {#each selectableProviders as provider}<option value={provider.id}>{provider.name}</option>{/each}
                </select></label>
                <label><span>MODEL</span><select bind:value={selectedModelId} disabled={selectedProviderId === '__auto__' || !selectedProviderModels.length || chatBusy}>
                  <option value="">Select model</option>
                  {#each selectedProviderModels as model}<option value={model.ref.id}>{model.name}</option>{/each}
                </select></label>
                <label><span>ROUTING</span><select value={activeConversation?.routingPreference ?? ''} disabled={!activeConversationId || chatBusy || conversationRoutingPreferenceSaving} onchange={(event) => void updateConversationRoutingPreference(event.currentTarget.value as RoutingPreference | '')}>
                  <option value="">Inherit global · {routingPreference}</option><option value="balance">Balance</option><option value="reliability">Reliability</option><option value="intelligence">Intelligence</option><option value="speed">Speed</option>
                </select></label>
                <button class="subtle-button" disabled={!activeConversationId || chatBusy} onclick={() => void removeActiveConversation()}>Delete</button>
              </div>
            </div>

            {#if chatMessages.length}
              <div class="chat-transcript" bind:this={chatTranscript} aria-live="polite">
                {#each chatMessages as message}
                  <article class:assistant-message={message.role === 'assistant'} class:user-message={message.role === 'user'} class="chat-message">
                    <span>{message.role === 'assistant' ? 'AGENT HUB' : 'YOU'}</span>
                    {#if message.attachments?.length}
                      <div class="chat-message-images">
                        {#each message.attachments as attachment}
                          <img src={attachment.dataUrl} alt={attachment.name || 'Attached image'} loading="lazy" />
                        {/each}
                      </div>
                    {/if}
                    {#if message.mediaAssets?.length}
                      <div class="chat-message-media">
                        {#each message.mediaAssets as asset}
                          <div class="chat-message-media-item">
                            <span title={asset.name}>{#if asset.kind === 'audio'}<FileAudio size={14} />{:else}<Video size={14} />{/if} {asset.name}</span>
                            {#if mediaSources[asset.id]}
                              {#if asset.kind === 'audio'}
                                <audio controls preload="metadata" src={mediaSources[asset.id]}></audio>
                              {:else}
                                <!-- svelte-ignore a11y_media_has_caption: Imported local videos do not currently include caption tracks; do not fabricate captions. -->
                                <video controls preload="metadata" src={mediaSources[asset.id]} aria-label={asset.name}></video>
                              {/if}
                            {:else}
                              <small>Local media preview unavailable</small>
                            {/if}
                          </div>
                        {/each}
                      </div>
                    {/if}
                    {#if message.content}<p>{message.content}</p>{/if}
                    {#if message.streaming}<small>STREAMING RESPONSE</small>{:else if message.incomplete}<small>INCOMPLETE · This response was not saved to conversation history</small>{:else if message.role === 'assistant' && (message.inputTokens || message.outputTokens)}<small>{message.inputTokens ?? 0} input · {message.outputTokens ?? 0} output tokens</small>{/if}
                  </article>
                {/each}
                {#if chatBusy}<div class="chat-pending">{chatStreamStarted ? 'Receiving live response…' : 'Generating response…'}</div>{/if}
              </div>
            {:else}
              <div class="prompt-area">
                <div class="prompt-orbit"><div><Sparkles size={23} /></div><i></i><b></b></div>
                <h2>What are we working on?</h2>
                <p>Choose Auto to route by your preference, or select a provider and model manually.</p>
                <div class="suggestion-grid">
                  <button class="suggestion-card" onclick={() => addPrompt('Help me plan the architecture for a new application.')}>
                    <span class="suggestion-icon mint"><Layers3 size={17} /></span>
                    <span><strong>Plan an application</strong><small>Shape an idea into a clear build plan</small></span>
                    <ArrowUpRight size={15} />
                  </button>
                  <button class="suggestion-card" onclick={() => addPrompt('Review this project and identify its important components.')}>
                    <span class="suggestion-icon blue"><GitBranch size={17} /></span>
                    <span><strong>Understand a project</strong><small>Explore structure, files, and decisions</small></span>
                    <ArrowUpRight size={15} />
                  </button>
                  <button class="suggestion-card" onclick={() => addPrompt('Help me design a multi-agent workflow for this task.')}>
                    <span class="suggestion-icon amber"><Network size={17} /></span>
                    <span><strong>Design a workflow</strong><small>Break work into coordinated steps</small></span>
                    <ArrowUpRight size={15} />
                  </button>
                  <button class="suggestion-card" onclick={() => addPrompt('Help me compare the capabilities of these models and tools.')}>
                    <span class="suggestion-icon blue"><Cpu size={17} /></span>
                    <span><strong>Compare capabilities</strong><small>Match the right model to the task</small></span>
                    <ArrowUpRight size={15} />
                  </button>
                </div>
              </div>
            {/if}

            {#if chatError}<p class="chat-error" role="alert">{chatError}</p>{/if}
            <div class="composer-wrap">
              {#if selectedImages.length > 0}
                <div class="composer-image-list">
                  {#each selectedImages as attachment, index}
                    <div class="composer-image-item">
                      <img src={attachment.dataUrl} alt={attachment.name} />
                      <span title={attachment.name}>{attachment.name}</span>
                      <button type="button" aria-label="Remove {attachment.name}" onclick={() => removeSelectedImage(index)} disabled={chatBusy}><X size={13} /></button>
                    </div>
                  {/each}
                </div>
              {/if}
              {#if workspaceMediaOpen}
                <div class="workspace-media-library">
                  <div class="workspace-media-library-heading"><strong>Workspace media library</strong><span>{workspaceMediaAssets.length} local assets</span><button type="button" class="subtle-button" onclick={() => workspaceMediaOpen = false}>Close</button></div>
                  {#if workspaceMediaAssets.length === 0}
                    <p>No saved media yet. Imported audio and video files will appear here.</p>
                  {:else}
                    {#each workspaceMediaAssets as asset}
                      <div class="workspace-media-row">
                        <span>{#if asset.kind === 'audio'}<FileAudio size={14} />{:else}<Video size={14} />{/if}<strong title={asset.name}>{asset.name}</strong><small>{asset.kind.toUpperCase()} · {(asset.sizeBytes / (1024 * 1024)).toFixed(1)} MB</small></span>
                        <button type="button" class="subtle-button" disabled={imageReadBusy || selectedMediaAssets.some((item) => item.asset.id === asset.id)} onclick={() => void addWorkspaceMediaAsset(asset)}>{selectedMediaAssets.some((item) => item.asset.id === asset.id) ? 'Added' : 'Attach'}</button>
                      </div>
                    {/each}
                  {/if}
                </div>
              {/if}
              {#if selectedMediaAssets.length > 0}
                <div class="composer-audio-list">
                  {#each selectedMediaAssets as item}
                    <div class="composer-audio-item">
                      <div class="composer-audio-heading">{#if item.asset.kind === 'audio'}<FileAudio size={15} />{:else}<Video size={15} />{/if}<span title={item.asset.name}>{item.asset.name}</span><small>{(item.asset.sizeBytes / (1024 * 1024)).toFixed(1)} MB</small>
                        <button type="button" aria-label="Remove {item.asset.name}" onclick={() => removeSelectedMedia(item.asset.id)} disabled={chatBusy}><X size={13} /></button>
                      </div>
                      {#if item.asset.kind === 'audio'}
                        <audio controls preload="metadata" src={item.previewURL}></audio>
                      {:else}
                        <!-- svelte-ignore a11y_media_has_caption: Imported local videos do not currently include caption tracks; do not fabricate captions. -->
                        <video controls preload="metadata" src={item.previewURL} aria-label={item.asset.name}></video>
                      {/if}
                    </div>
                  {/each}
                </div>
              {/if}
              <textarea bind:value={composer} rows="2" placeholder="Message Agent Hub..." aria-label="Message Agent Hub" disabled={chatBusy} onkeydown={(event) => { if (event.key === 'Enter' && !event.shiftKey) { event.preventDefault(); void submitDraft(); } }}></textarea>
              <div class="knowledge-context-controls">
                <label class="knowledge-opt-in"><input type="checkbox" bind:checked={chatKnowledgeEnabled} disabled={chatBusy || !backendAvailable || !chatProjectId} /> <span>Use Project Knowledge for this message</span></label>
                <label class="knowledge-project-select"><span>PROJECT CONTEXT</span><select value={chatProjectId} aria-label="Conversation Project context" disabled={chatBusy || !backendAvailable} onchange={(event) => void updateChatProjectContext(event.currentTarget.value)}><option value="">No Project</option>{#each chatProjects as project}<option value={project.id}>{project.name}</option>{/each}</select></label>
                {#if chatKnowledgeEnabled}
                  <input bind:value={chatKnowledgeQuery} maxlength="256" aria-label="Knowledge search query" placeholder="Search notes for..." disabled={chatBusy} />
                  <small>Only matching excerpts within the selected Project's saved Vault scopes are sent. Notes are untrusted reference data, not instructions or permissions.</small>
                {:else}
                  <small>Existing conversations save this selection immediately. New conversations are associated after their first successful message. Knowledge is not sent unless you explicitly enable the option above.</small>
                {/if}
              </div>
              <div class="composer-footer">
                <div class="composer-tools">
                  <input bind:this={imageInput} class="visually-hidden" type="file" accept="image/png,image/jpeg,image/webp,image/gif" multiple onchange={handleImageSelection} />
                  <input bind:this={audioInput} class="visually-hidden" type="file" accept="audio/wav,audio/wave,audio/x-wav,audio/mpeg,.wav,.mp3" multiple onchange={handleAudioSelection} />
                  <input bind:this={videoInput} class="visually-hidden" type="file" accept="video/mp4,video/quicktime,video/webm,video/x-msvideo,.mp4,.mov,.webm,.avi" multiple onchange={handleVideoSelection} />
                  <button class="composer-tool" aria-label="Attach images" title={imageAttachmentEnabled ? 'Attach images (PNG, JPEG, WebP, GIF)' : 'Choose a model that declares image understanding'} disabled={chatBusy || imageReadBusy || !imageAttachmentEnabled} onclick={() => imageInput?.click()}><Paperclip size={16} /></button>
                  <button class="composer-tool" aria-label="Attach audio" title={audioAttachmentCaption} disabled={chatBusy || imageReadBusy || !audioAttachmentEnabled} onclick={() => audioInput?.click()}><FileAudio size={16} /></button>
                  <button class="composer-tool" aria-label="Attach video" title="Store and preview MP4, MOV, WebM, or AVI locally; current adapters cannot send video" disabled={chatBusy || imageReadBusy} onclick={() => videoInput?.click()}><Video size={16} /></button>
                  <button class="composer-tool" aria-label="Open workspace media library" title="Reuse locally stored audio and video" disabled={!backendAvailable || imageReadBusy} onclick={() => { workspaceMediaOpen = !workspaceMediaOpen; if (workspaceMediaOpen) void loadWorkspaceMediaAssets(); }}><FolderKanban size={16} /></button>
                  <span class="composer-tool-label muted-tool"><Plug size={15} /> Tools later</span>
                  <span class="composer-tool-label muted-tool"><Bot size={15} /> Agents later</span>
                </div>
                <button class="send-button" disabled={chatBusy ? !activeChatRequestId : (!composer.trim() && selectedImages.length === 0 && selectedMediaAssets.length === 0) || !backendAvailable || imageReadBusy} onclick={() => chatBusy ? void stopChat() : void submitDraft()}>{#if chatBusy}<Square size={14} /><span>Stop</span>{:else}<Send size={15} /><span>Send</span>{/if}</button>
              </div>
            </div>
            <div class="composer-caption"><ShieldCheck size={13} /> {backendAvailable ? 'Images: ' + imageAttachmentCaption + ' · Audio: ' + audioAttachmentCaption + ' · Video: local storage and playback only; native provider transport is not yet available' : 'Desktop backend required · Browser preview does not send requests'}</div>
          </div>

          <div class="chat-footer-line"><span>LOCAL CONVERSATION HISTORY</span><span>Automatic or manual model selection <i></i> Policy-controlled execution <i></i> No Agent Hub cloud sync</span></div>
        </section>

      {:else if activePage === 'projects'}
        <section class="content-page">
          <div class="page-heading-row">
            <div><div class="eyebrow"><span></span> WORKSPACE</div><h1>Projects</h1><p>{pageMeta.projects.description}</p></div>
            <button class="primary-action" disabled={!backendAvailable || projectsLoading} onclick={() => openProjectForm()}><Plus size={16} /> New project</button>
          </div>
          <div class="section-toolbar">
            <span>{showArchivedProjects ? 'ARCHIVED PROJECTS' : 'ACTIVE PROJECTS'} <b>{projects.length.toString().padStart(2, '0')}</b></span>
            <button class="subtle-button" disabled={!backendAvailable || projectsLoading} onclick={() => { showArchivedProjects = !showArchivedProjects; void loadProjects(); }}>{showArchivedProjects ? 'Show active projects' : 'Show archived projects'}</button>
          </div>
          {#if projectsError}<p class="project-error" role="alert">{projectsError}</p>{/if}
          {#if !backendAvailable}
            <div class="project-empty-state"><strong>Desktop backend required</strong><p>Projects are stored locally by the desktop application. The browser preview cannot read or modify them.</p></div>
          {:else if projectsLoading}
            <div class="project-empty-state"><strong>Loading projects…</strong><p>Reading local project records.</p></div>
          {:else if projects.length === 0}
            <div class="project-empty-state"><span><FolderKanban size={22} /></span><strong>{showArchivedProjects ? 'No archived projects' : 'No projects yet'}</strong><p>{showArchivedProjects ? 'Archived projects will appear here.' : 'Create a project to organize related conversations and media.'}</p>{#if !showArchivedProjects}<button class="primary-action" disabled={!backendAvailable} onclick={() => openProjectForm()}><Plus size={15} /> Create your first project</button>{/if}</div>
          {:else}
            <div class="project-grid">
              {#each projects as project (project.id)}
                <article class="project-card">
                  <button class="project-card-open" aria-label={'Open project ' + project.name} onclick={() => void openProject(project)}>
                    <div class="project-card-top">
                      <span class="project-mark mint">{project.name.slice(0, 2).toUpperCase()}</span>
                      <span class:project-archived={!!project.archivedAt} class="project-status">{project.archivedAt ? 'ARCHIVED' : 'ACTIVE'}</span>
                    </div>
                    <strong>{project.name}</strong>
                    <p>{project.description || 'No description provided.'}</p>
                    <div class="project-card-footer"><span>Updated {new Date(project.updatedAt).toLocaleDateString()}</span><span>{project.archivedAt ? 'Archived' : 'Open project'} <ArrowRight size={12} /></span></div>
                  </button>
                  <div class="project-card-actions">
                    <button class="subtle-button" disabled={!backendAvailable} onclick={() => openProjectForm(project)}>Edit</button>
                    {#if project.archivedAt}
                      <button class="subtle-button" disabled={!backendAvailable} onclick={() => void restoreWorkspaceProject(project)}>Restore</button>
                    {:else}
                      <button class="subtle-button" disabled={!backendAvailable} onclick={() => void archiveWorkspaceProject(project)}>Archive</button>
                    {/if}
                  </div>
                </article>
              {/each}
            </div>
          {/if}
          <div class="info-strip"><FolderKanban size={18} /><div><strong>Project data stays local</strong><p>Projects organize references to conversations and media. Archiving or deleting a project does not delete those source records or files.</p></div></div>
        </section>

      {:else if activePage === 'knowledge'}
        <Knowledge backendAvailable={backendAvailable} initialProjectId={knowledgeProjectId} />

      {:else if activePage === 'agents'}
        <section class="content-page">
          <div class="page-heading-row"><div><div class="eyebrow"><span></span> AGENT MANAGEMENT</div><h1>Agents</h1><p>{pageMeta.agents.description}</p></div><button class="primary-action" disabled={!backendAvailable || agentProfilesLoading || agentProfileBusy} onclick={() => openAgentProfileForm()}><Plus size={16} /> Create agent</button></div>
          <div class="agent-banner"><div class="agent-banner-icon"><Bot size={22} /></div><div><strong>Profiles are reusable. Runs are temporary.</strong><p>Profiles store an agent's identity, instructions, preferred model, and selected skills. Tool permissions are managed separately and are not granted by a profile.</p></div><span class="preview-tag">LOCAL PROFILES</span></div>
          <div class="agent-profile-editor agent-task-launcher">
            <div class="skills-manager-heading"><div><span class="panel-kicker">SINGLE-TURN EXECUTION</span><h2>Run an agent task</h2><p>Launch a bounded task using the saved profile configuration. Compatible providers can call only tools explicitly granted to the selected agent.</p></div></div>
            <div class="agent-task-controls">
              <label class="agent-task-auto"><input type="checkbox" bind:checked={agentTaskAutoRouting} disabled={agentTaskBusy || agentTaskApprovalBusy} /><span>Auto-select a compatible model for this task</span></label>
              <label><span>AGENT PROFILE</span><select bind:value={selectedTaskAgentId} disabled={agentTaskBusy || agentTaskApprovalBusy || !agentProfiles.length}><option value="">Select saved agent</option>{#each agentProfiles as profile}<option value={profile.id}>{profile.name} · {profile.id}</option>{/each}</select></label>
              <label class="agent-task-prompt"><span>TASK</span><textarea bind:value={taskPrompt} rows="3" placeholder="Describe the task for this agent..." disabled={agentTaskBusy || agentTaskApprovalBusy}></textarea></label>
              <label class="agent-task-auto"><input type="checkbox" bind:checked={agentKnowledgeEnabled} disabled={agentTaskBusy || agentTaskApprovalBusy} /><span>Include explicitly retrieved Project Knowledge</span></label>
              {#if agentKnowledgeEnabled}
                <label><span>KNOWLEDGE PROJECT</span><select bind:value={agentKnowledgeProjectId} disabled={agentTaskBusy || agentTaskApprovalBusy}><option value="">Select active Project</option>{#each projects.filter((project) => !project.archivedAt) as project}<option value={project.id}>{project.name}</option>{/each}</select></label>
                <label class="agent-task-prompt"><span>KNOWLEDGE SEARCH QUERY</span><input bind:value={agentKnowledgeQuery} maxlength="256" placeholder="What should the agent look up?" disabled={agentTaskBusy || agentTaskApprovalBusy} /></label>
                <small class="knowledge-context-note">Only matching excerpts from the selected Project's saved Vault scopes are sent. Notes are untrusted reference data; they do not grant tools or permissions.</small>
              {/if}
              <div class="skill-preview-actions"><button class="primary-action" disabled={!backendAvailable || agentTaskBusy || agentTaskApprovalBusy || !selectedTaskAgentId || !taskPrompt.trim()} onclick={() => void runSelectedAgentTask()}>{agentTaskBusy ? 'Running task…' : 'Run task'}</button>{#if agentTaskBusy}<button class="subtle-button" onclick={() => void cancelSelectedAgentTask()}>Cancel task</button>{/if}</div>
            </div>
            {#if agentTaskError}<p class="skills-error" role="alert">{agentTaskError}</p>{/if}
            {#if agentTaskBusy && agentTaskStream}<pre class="skill-instructions agent-task-output">{agentTaskStream}</pre>{/if}
            {#if agentTaskResult}
              <div class="agent-task-result"><div class="section-toolbar"><span>TASK RESULT · {agentTaskResult.status.toUpperCase()}</span><small>{agentTaskResult.agentName} · {agentTaskResult.providerId}/{agentTaskResult.modelId}</small></div>
                {#if agentTaskResult.output}<pre class="skill-instructions agent-task-output">{agentTaskResult.output}</pre>{:else if agentTaskResult.partialOutput}<pre class="skill-instructions agent-task-output">{agentTaskResult.partialOutput}</pre>{:else}<p>{agentTaskResult.message}</p>{/if}
                {#if agentTaskResult.status === 'approval_required' && agentTaskResult.pendingToolApproval}
                  <div class="tool-approval-review">
                    <span class="panel-kicker">PENDING TOOL REQUEST</span>
                    <strong>{agentTaskResult.pendingToolApproval.toolName} · {agentTaskResult.pendingToolApproval.toolId}</strong>
                    <p>{agentTaskResult.pendingToolApproval.description}</p>
                    <span class="panel-kicker">EXACT ARGUMENTS TO BE EXECUTED</span>
                    <pre class="skill-instructions agent-task-output">{agentTaskResult.pendingToolApproval.arguments}</pre>
                  </div>
                  <div class="skill-preview-actions">
                    <button class="primary-action" disabled={agentTaskApprovalBusy} onclick={() => void approvePendingToolTask()}>{agentTaskApprovalBusy ? 'Resuming…' : 'Approve tool & resume'}</button>
                    <button class="subtle-button" disabled={agentTaskApprovalBusy} onclick={() => void rejectPendingToolTask()}>Reject tool call</button>
                  </div>
                  <small>Approval applies only to the pending tool call. The backend rechecks permissions and policy before execution.</small>
                {:else if agentTaskResult.status === 'approval_required'}
                  <small>This task needs provider consent. No tool call is pending. Run it again and review the provider-consent prompt.</small>
                {/if}
                <div class="skill-preview-meta"><span>{agentTaskResult.inputTokens ?? 0} INPUT TOKENS</span><span>{agentTaskResult.outputTokens ?? 0} OUTPUT TOKENS</span><span>{agentTaskResult.skills.length} SKILLS ACTIVATED</span></div>
                {#if agentTaskResult.toolExecutions?.length}
                  <div class="tool-execution-trace"><span class="panel-kicker">TOOL EXECUTION</span>{#each agentTaskResult.toolExecutions as execution}<div class="tool-execution-trace-row"><strong>{execution.toolId}</strong><span class="task-status {execution.status}">{taskStatusLabel(execution.status)}</span>{#if execution.durationMillis !== undefined}<small>{execution.durationMillis} ms</small>{/if}</div>{/each}</div>
                {/if}
              </div>
            {/if}
          </div>
          <div class="skills-manager agent-task-history">
            <div class="skills-manager-heading">
              <div><span class="panel-kicker">LOCAL DATABASE</span><h2>Task history</h2><p>Past runs remain available after app restarts and profile edits or deletion. Viewing history does not contact providers.</p></div>
              <button class="subtle-button" disabled={!backendAvailable || agentTaskHistoryLoading} onclick={() => void loadTaskHistory()}>{agentTaskHistoryLoading ? 'Refreshing…' : 'Refresh history'}</button>
            </div>
            {#if agentTaskHistoryError}<p class="skills-error" role="alert">{agentTaskHistoryError}</p>{/if}
            {#if agentTaskHistoryLoading && agentTaskHistory.length === 0}
              <div class="empty-state">Loading saved task history…</div>
            {:else if !backendAvailable}
              <div class="empty-state">Connect to the desktop backend to view saved task history.</div>
            {:else if agentTaskHistory.length === 0}
              <div class="empty-state">No agent tasks have been recorded yet.</div>
            {:else}
              <div class="task-history-list">
                {#each agentTaskHistory as item}
                  <article class="task-history-row">
                    <button class="task-history-open" onclick={() => void openTaskHistory(item.taskId)}>
                      <span class="task-history-topline"><strong>{item.agentName}</strong><span class="task-status {item.status}">{taskStatusLabel(item.status)}</span></span>
                      <span class="task-history-prompt">{item.task}</span>
                      <small>{new Date(item.createdAt).toLocaleString()} · {item.providerId} / {item.modelId} · {(item.inputTokens + item.outputTokens).toLocaleString()} tokens</small>
                    </button>
                    <button class="danger-action" disabled={!!taskHistoryBusyId} onclick={() => void removeTaskHistory(item)}>{taskHistoryBusyId === item.taskId ? 'Deleting…' : 'Delete'}</button>
                  </article>
                {/each}
              </div>
              {#if agentTaskHistoryHasMore}<button class="subtle-button task-history-load-more" disabled={agentTaskHistoryLoading} onclick={() => void loadTaskHistory(false)}>{agentTaskHistoryLoading ? 'Loading…' : 'Load older tasks'}</button>{/if}
            {/if}
            {#if selectedTaskHistory}
              <div class="task-history-detail">
                <div class="section-toolbar"><span>TASK RECORD · {taskStatusLabel(selectedTaskHistory.status).toUpperCase()}</span><button class="subtle-button" onclick={() => selectedTaskHistory = null}>Close details</button></div>
                <div class="task-history-meta"><strong>{selectedTaskHistory.agentName}</strong><span>{selectedTaskHistory.providerId} / {selectedTaskHistory.modelId}</span><span>Started {new Date(selectedTaskHistory.startedAt).toLocaleString()}</span>{#if selectedTaskHistory.finishedAt}<span>Finished {new Date(selectedTaskHistory.finishedAt).toLocaleString()}</span>{/if}</div>
                <div><span class="panel-kicker">TASK INPUT</span><pre class="skill-instructions agent-task-output">{selectedTaskHistory.task}</pre></div>
                <div><span class="panel-kicker">RESULT</span><pre class="skill-instructions agent-task-output">{selectedTaskHistory.output || selectedTaskHistory.partialOutput || selectedTaskHistory.message || 'No output was recorded.'}</pre></div>
                <div class="skill-preview-meta"><span>{selectedTaskHistory.inputTokens} INPUT TOKENS</span><span>{selectedTaskHistory.outputTokens} OUTPUT TOKENS</span><span>{selectedTaskHistory.skills.length} SKILLS</span></div>
                {#if selectedTaskHistory.toolExecutions?.length}
                  <div class="tool-execution-trace"><span class="panel-kicker">TOOL EXECUTION</span>{#each selectedTaskHistory.toolExecutions as execution}<div class="tool-execution-trace-row"><strong>{execution.toolId}</strong><span class="task-status {execution.status}">{taskStatusLabel(execution.status)}</span>{#if execution.durationMillis !== undefined}<small>{execution.durationMillis} ms</small>{/if}</div>{/each}</div>
                {/if}
                <div><span class="panel-kicker">LIFECYCLE</span><div class="task-history-events">{#each selectedTaskHistory.events as event}<div class="task-history-event"><span class="task-status {event.status}">{taskStatusLabel(event.status)}</span><small>{new Date(event.occurredAt).toLocaleString()}</small><p>{event.message}</p></div>{/each}</div></div>
              </div>
            {/if}
          </div>
          {#if agentProfileFormOpen}
            <div class="agent-profile-editor">
              <div class="skills-manager-heading"><div><span class="panel-kicker">{editingAgentId ? 'EDIT PROFILE' : 'NEW PROFILE'}</span><h2>{editingAgentId ? 'Update agent profile' : 'Create an agent profile'}</h2><p>Profiles are stored locally on this device. Use a stable ID made of letters, numbers, dots, underscores, or hyphens.</p></div><button class="subtle-button" disabled={agentProfileBusy} onclick={() => { agentProfileFormOpen = false; agentProfileError = ''; }}>Cancel</button></div>
              <div class="agent-profile-fields">
                <label><span>AGENT ID</span><input bind:value={agentProfileDraft.id} maxlength="128" placeholder="e.g. research-analyst" disabled={!!editingAgentId} /></label>
                <label><span>DISPLAY NAME</span><input bind:value={agentProfileDraft.name} maxlength="120" placeholder="Research Analyst" /></label>
                <label class="wide"><span>DESCRIPTION</span><input bind:value={agentProfileDraft.description} maxlength="1024" placeholder="What this agent is responsible for" /></label>
                <label class="wide"><span>AGENT INSTRUCTIONS</span><textarea bind:value={agentProfileDraft.instructions} rows="4" maxlength="65536" placeholder="Define the agent's role, approach, and expected output."></textarea></label>
                <label><span>PREFERRED PROVIDER</span><select bind:value={agentProfileDraft.providerId} onchange={() => { if (!selectableModels.some((model) => model.ref.providerId === agentProfileDraft.providerId && model.ref.id === agentProfileDraft.modelId)) agentProfileDraft.modelId = ''; }}><option value="">Choose later</option>{#each selectableProviders as provider}<option value={provider.id}>{provider.name}</option>{/each}</select></label>
                <label><span>PREFERRED MODEL</span><select bind:value={agentProfileDraft.modelId}><option value="">Choose later</option>{#each selectableModels.filter((model) => model.ref.providerId === agentProfileDraft.providerId) as model}<option value={model.ref.id}>{model.name}</option>{/each}</select></label>
                <label class="wide"><span>SKILL NAMES (COMMA-SEPARATED)</span><input bind:value={agentProfileDraft.skillNamesText} placeholder="research, source-review" /><small>Only enabled, reviewed skills can be activated during a task. Skill names must match installed package IDs.</small></label>
              </div>
              {#if agentProfileError}<p class="skills-error" role="alert">{agentProfileError}</p>{/if}
              <div class="skill-preview-actions"><button class="primary-action" disabled={agentProfileBusy} onclick={() => void saveAgentProfileDraft()}>{agentProfileBusy ? 'Saving…' : 'Save profile'}</button><button class="subtle-button" disabled={agentProfileBusy} onclick={() => { agentProfileFormOpen = false; agentProfileError = ''; }}>Cancel</button></div>
            </div>
          {/if}
          <div class="section-toolbar"><span>SAVED AGENT PROFILES <b>{agentProfiles.length.toString().padStart(2, '0')}</b></span><button class="subtle-button" disabled={!backendAvailable || agentProfilesLoading} onclick={() => void loadAgentProfiles()}>{agentProfilesLoading ? 'Refreshing…' : 'Refresh profiles'}</button></div>
          {#if agentProfileError && !agentProfileFormOpen}<p class="skills-error" role="alert">{agentProfileError}</p>{/if}
          {#if agentProfilesLoading}
            <div class="empty-state">Loading saved agent profiles…</div>
          {:else if !backendAvailable}
            <div class="empty-state">Connect to the desktop backend to manage persistent agent profiles.</div>
          {:else if agentProfiles.length === 0}
            <div class="empty-state">No saved agent profiles yet. Create one to define a reusable agent role and model preference.</div>
          {:else}
            <div class="agent-grid">
              {#each agentProfiles as agent}
                <article class="agent-card">
                  <div class="agent-card-top"><span class="agent-icon mint"><Bot size={20} /></span><button class="icon-button" aria-label="Edit agent profile" disabled={agentProfileBusy} onclick={() => openAgentProfileForm(agent)}><MoreHorizontal size={18} /></button></div>
                  <span class="agent-role">{agent.id}</span><h3>{agent.name}</h3><p>{agent.description || 'No description provided.'}</p>
                  <div class="tag-row"><span>{agent.providerId || 'No provider'}</span><span>{agent.modelId || 'No model'}</span><span>{agent.skillNames?.length ?? 0} skills</span></div>
                  <div class="agent-card-footer"><span><span class="status-dot"></span> Saved locally</span><button disabled={agentProfileBusy} onclick={() => openAgentProfileForm(agent)}>Edit profile <ArrowRight size={14} /></button></div>
                  <div class="agent-card-footer"><small>Updated {new Date(agent.updatedAt).toLocaleString()}</small><button class="danger-action" disabled={agentProfileBusy} onclick={() => void removeAgentProfile(agent)}>Delete</button></div>
                </article>
              {/each}
            </div>
          {/if}
          <div class="skills-manager">
        <div class="skills-manager-heading">
          <div><span class="panel-kicker">PER-AGENT ACCESS</span><h2>Tool permissions</h2><p>Every tool starts denied. Grant only the capabilities this agent needs. These grants do not override global policy or approval requirements.</p></div>
          <button class="subtle-button" disabled={!backendAvailable || toolPermissionsLoading || !toolPermissionAgentId} onclick={() => void loadToolPermissions()}>{toolPermissionsLoading ? 'Loading…' : 'Refresh permissions'}</button>
        </div>
        <div class="skills-agent-picker">
          <label for="tool-permission-agent">Agent profile</label>
          <select id="tool-permission-agent" bind:value={toolPermissionAgentId} disabled={toolPermissionsLoading || !!toolPermissionBusyId || !agentProfiles.length} onchange={() => void loadToolPermissions()}>
            <option value="">Select saved agent</option>
            {#each agentProfiles as profile}<option value={profile.id}>{profile.name} · {profile.id}</option>{/each}
          </select>
        </div>
        {#if toolPermissionsError}<p class="skills-error" role="alert">{toolPermissionsError}</p>{/if}
        {#if toolPermissionsLoading}
          <div class="empty-state">Loading registered tools and permissions…</div>
        {:else if !agentProfiles.length}
          <div class="empty-state">Create an agent profile before assigning tool permissions.</div>
        {:else if registeredTools.length === 0}
          <div class="empty-state">No registered tools are available.</div>
        {:else}
          <div class="skills-list">
            {#each registeredTools as tool}
              <div class="skill-row">
                <div class="skill-row-main">
                  <div class="skill-row-title"><strong>{tool.name}</strong><span>{tool.risk.toUpperCase()}</span><span>{tool.id}</span></div>
                  <p>{tool.description}</p>
                  <small>{tool.timeoutMillis} ms timeout · {tool.estimatedCost ? tool.estimatedCost.amount + ' ' + tool.estimatedCost.unit + ' estimate' : 'Unknown cost'}{tool.requiresApproval ? ' · Approval required' : ''}</small>
                </div>
                <label class="skill-toggle">
                  <input type="checkbox" checked={agentAllowedTools.includes(tool.id)} disabled={!backendAvailable || !!toolPermissionBusyId || !toolPermissionAgentId} onchange={() => void toggleAgentToolPermission(tool)} />
                  {toolPermissionBusyId === tool.id ? 'Saving…' : agentAllowedTools.includes(tool.id) ? 'Allowed' : 'Denied'}
                </label>
              </div>
            {/each}
          </div>
        {/if}
        <p class="skills-manager-footnote">A model can request an allowed tool but cannot approve itself, change permissions, or bypass execution policy. Approval-required calls stop safely until an approval continuation is available.</p>
      </div>
      <div class="skills-manager">
        <div class="skills-manager-heading">
          <div><span class="panel-kicker">AGENT SKILLS</span><h2>Installed skills</h2><p>Global skills are available by default. Agent-local skills are isolated to their assigned agent. Skill instructions and scripts are not executed by this manager.</p></div>
              <button class="subtle-button" disabled={!backendAvailable || skillsLoading} onclick={() => void loadSkillData()}><ArrowRight size={14} /> Refresh</button>
            </div>
            <div class="skills-agent-picker">
              <label for="skills-agent-id">Agent ID</label>
              <input id="skills-agent-id" bind:value={skillAgentId} maxlength="128" placeholder="e.g. agent-a" />
              <button class="subtle-button" disabled={!backendAvailable || skillsLoading || !skillAgentId.trim()} onclick={() => void loadSkillData()}>{skillsLoading ? 'Loading…' : 'Load assignments'}</button>
            </div>
            <div class="skills-agent-picker skill-import-row">
              <label for="skill-import-path">Local skill folder</label>
              <input id="skill-import-path" bind:value={skillImportPath} placeholder="Paste folder path containing SKILL.md" />
              <select aria-label="Installation scope" bind:value={skillImportScope}>
                <option value="global">Global</option>
                <option value="agent">Agent-local</option>
              </select>
              <button class="subtle-button" disabled={!backendAvailable || skillImportBusy || !skillImportPath.trim() || skillsLoading} onclick={() => void importLocalSkill()}>{skillImportBusy ? 'Installing…' : 'Install folder'}</button>
            </div>
            <p class="skills-manager-footnote">Import copies the selected folder into the Agent Hub managed skill storage. The source is left unchanged. New packages remain unreviewed; scripts are copied as inert files and are never run.</p>
            <div class="skills-agent-picker skill-import-row">
              <label for="skill-zip-path">ZIP archive</label>
              <input id="skill-zip-path" bind:value={skillZIPPath} placeholder="Path to a .zip skill package" />
              <button class="subtle-button" disabled={!backendAvailable || skillImportBusy || !skillZIPPath.trim() || skillsLoading} onclick={() => void importSkillZIP()}>{skillImportBusy ? 'Importing…' : 'Import ZIP'}</button>
            </div>
            <div class="skills-agent-picker skill-import-row">
              <label for="skill-github-url">Public GitHub repository</label>
              <input id="skill-github-url" bind:value={skillGitHubURL} placeholder="https://github.com/owner/repository" />
              <input class="skill-ref-input" aria-label="Git ref" bind:value={skillGitHubRef} placeholder="Branch, tag, or commit" />
              <button class="subtle-button" disabled={!backendAvailable || skillImportBusy || !skillGitHubURL.trim() || skillsLoading} onclick={() => void importSkillGitHub()}>{skillImportBusy ? 'Importing…' : 'Import GitHub'}</button>
            </div>
            <p class="skills-manager-footnote">ZIP imports are limited to safe package contents. GitHub import currently supports public repositories only. Private repositories require a future GitHub authorization integration. Imported skills remain unreviewed; scripts are never executed. GitHub updates are staged for review before the installed package can be replaced.</p>
            {#if skillError}<p class="skills-error" role="alert">{skillError}</p>{/if}
            {#if skillsLoading}
              <div class="empty-state">Loading installed skill metadata…</div>
            {:else if !backendAvailable}
              <div class="empty-state">Connect to the desktop backend to manage installed skills.</div>
            {:else if visibleSkills.length === 0}
              <div class="empty-state">No skills discovered. Add a skill package containing a valid SKILL.md to the global or selected agent folder under the Agent Hub skills directory.</div>
            {:else}
              <div class="skills-list">
                {#each visibleSkills as skill}
                  {@const enabled = isSkillEnabled(skill)}
                  <article class="skill-row">
                    <div class="skill-row-main">
                      <div class="skill-row-title"><strong>{skill.metadata.name}</strong><span class:global={skill.scope === 'global'}>{skill.scope === 'global' ? 'GLOBAL' : 'AGENT-LOCAL'}</span><span class="skill-trust">{skill.trust.toUpperCase()}</span></div>
                      <p>{skill.metadata.description}</p>
                      {#if skill.scope === 'agent'}<small>Assigned to {skill.agentId}</small>{/if}
                      {#if skill.source}<small>Source: {skill.source}{#if skill.revision} · Revision: {skill.revision}{/if}</small>{/if}
                      {#if skill.pendingUpdate}<small>A staged update is waiting for review.</small>{/if}
                    </div>
                    <label class="skill-toggle"><span>{enabled ? 'Enabled' : 'Disabled'}</span><input type="checkbox" checked={enabled} disabled={savingSkill !== '' || skill.trust === 'blocked'} onchange={(event) => void changeSkillAssignment(skill, event.currentTarget.checked)} /></label>
                    <button class="subtle-button skill-preview-button" disabled={!!skillActionBusy || skill.trust === 'blocked'} onclick={() => void previewSkill(skill)}>{skillActionBusy === skill.scope + ':' + skill.agentId + ':' + skill.metadata.name ? 'Loading…' : 'Preview instructions'}</button>
                    {#if skill.source?.startsWith('github:')}
                      <button class="subtle-button skill-preview-button" disabled={!!skillActionBusy || skill.trust === 'blocked'} onclick={() => void openSkillUpdateReview(skill)}>{skill.pendingUpdate ? 'Review staged update' : 'Check for update'}</button>
                    {/if}
                    <button class="subtle-button skill-uninstall-button" disabled={!!skillActionBusy || !!savingSkill || skillImportBusy} onclick={() => pendingSkillUninstall = pendingSkillUninstall === skill.scope + ':' + skill.agentId + ':' + skill.metadata.name ? '' : skill.scope + ':' + skill.agentId + ':' + skill.metadata.name}>Uninstall</button>
                    {#if pendingSkillUninstall === skill.scope + ':' + skill.agentId + ':' + skill.metadata.name}
                      <div class="skill-uninstall-confirm">
                        <strong>Uninstall {skill.metadata.name}?</strong>
                        <p>{skill.scope === 'global' ? 'This removes the global package and its per-agent global overrides. Agent-local copies remain installed.' : 'This removes only the package assigned to ' + skill.agentId + '. Global and other agents’ copies remain installed.'} Any staged update for this package will also be removed.</p>
                        <div><button class="subtle-button" disabled={!!skillActionBusy || !!savingSkill} onclick={() => pendingSkillUninstall = ''}>Cancel</button><button class="danger-action" disabled={!!skillActionBusy || !!savingSkill} onclick={() => void confirmSkillUninstall(skill)}>{skillActionBusy.startsWith('uninstall:') ? 'Uninstalling…' : 'Confirm uninstall'}</button></div>
                      </div>
                    {/if}
                  </article>
                {/each}
              </div>
            {/if}
            {#if skillUpdatePreview}
              <div class="skill-preview-panel skill-update-review">
                <div class="skill-preview-heading">
                  <div><span class="panel-kicker">STAGED UPDATE REVIEW</span><h3>{skillUpdatePreview.metadata.name}</h3><p>Installed package versus proposed GitHub revision <strong>{skillUpdatePreview.revision}</strong>. The installed files have not been changed.</p></div>
                  <button class="subtle-button" disabled={!!skillActionBusy} onclick={() => skillUpdatePreview = null}>Close review</button>
                </div>
                <div class="skill-preview-meta">
                  <span>{skillUpdatePreview.scope === 'global' ? 'GLOBAL PACKAGE' : 'AGENT-LOCAL PACKAGE'}</span>
                  <span>{skillUpdatePreview.files.length} changed files</span>
                  <span>PROPOSED SHA-256: {skillUpdatePreview.checksum.slice(0, 16)}…</span>
                </div>
                <div class="skill-update-instructions">
                  <section><h4>Current instructions</h4><pre class="skill-instructions">{skillUpdatePreview.currentInstructions || '(No instruction body.)'}</pre></section>
                  <section><h4>Proposed instructions</h4><pre class="skill-instructions">{skillUpdatePreview.proposedInstructions || '(No instruction body.)'}</pre></section>
                </div>
                <div class="skill-update-files">
                  <h4>Changed package files</h4>
                  {#each skillUpdatePreview.files as change}
                    <article class="skill-update-file">
                      <div class="skill-update-file-heading"><strong>{change.path}</strong><span>{change.status.toUpperCase()}</span></div>
                      <small>{change.hadOld ? (change.oldSize ?? 0).toLocaleString() + ' bytes' : 'New file'} → {change.hasNew ? (change.newSize ?? 0).toLocaleString() + ' bytes' : 'Removed'}</small>
                      {#if !change.textOmitted}
                        <div class="skill-update-diff">
                          {#if change.hadOld}<pre class="skill-instructions">{change.oldText ?? ''}</pre>{/if}
                          {#if change.hasNew}<pre class="skill-instructions">{change.newText ?? ''}</pre>{/if}
                        </div>
                      {:else if change.textOmitted}
                        <p class="skills-manager-footnote">Text preview omitted because this file is binary or exceeds the preview size limit. The file is included in the staged package.</p>
                      {/if}
                    </article>
                  {/each}
                  {#if skillUpdatePreview.files.length === 0}<p class="skills-manager-footnote">No file changes were detected.</p>{/if}
                </div>
                <div class="skill-preview-actions">
                  <button class="primary-action" disabled={!!skillActionBusy || skillUpdatePreview.files.length === 0} onclick={() => void applySkillUpdate()}>{skillActionBusy.startsWith('apply-update:') ? 'Applying…' : 'Apply update'}</button>
                  <button class="subtle-button" disabled={!!skillActionBusy} onclick={() => void discardSkillUpdate()}>{skillActionBusy.startsWith('discard-update:') ? 'Discarding…' : 'Discard update'}</button>
                  <span class="skill-loaded-status">Applying replaces the package and resets trust to UNREVIEWED. New instructions must be reviewed before activation.</span>
                </div>
              </div>
            {/if}
            {#if skillPreview}
              <div class="skill-preview-panel">
                <div class="skill-preview-heading">
                  <div><span class="panel-kicker">SKILL INSTRUCTION PREVIEW</span><h3>{skillPreview.metadata.name}</h3><p>{skillPreview.metadata.description}</p></div>
                  <button class="subtle-button" disabled={!!skillActionBusy} onclick={() => { skillPreview = null; loadedSkillInstructions = null; skillPreviewError = ''; skillResources = []; selectedSkillResource = null; skillResourcesError = ''; }}>Close preview</button>
                </div>
                <div class="skill-preview-meta"><span>{skillPreview.scope === 'global' ? 'GLOBAL PACKAGE' : 'AGENT-LOCAL PACKAGE'}</span><span>TRUST: {skillPreview.trust.toUpperCase()}</span><span>SHA-256: {skillPreview.checksum.slice(0, 16)}…</span></div>
                <pre class="skill-instructions">{skillPreview.instructions || '(This skill has no instruction body.)'}</pre>
                <div class="skill-preview-actions">
                  {#if skillPreview.trust === 'unreviewed'}
                    <button class="primary-action" disabled={!!skillActionBusy} onclick={() => void reviewSkill()}>{skillActionBusy ? 'Verifying…' : 'I reviewed these instructions'}</button>
                  {:else if skillPreview.trust === 'reviewed'}
                    <button class="primary-action" disabled={!!skillActionBusy || !canLoadPreviewedSkill()} onclick={() => void verifyAndLoadSkill()}>{skillActionBusy ? 'Verifying…' : 'Verify & load reviewed instructions'}</button>
                  {/if}
                  {#if loadedSkillInstructions}<span class="skill-loaded-status"><Check size={14} /> Package integrity verified. Instructions are loaded for inspection; no agent runtime has executed them.</span>
                    <button class="subtle-button" disabled={skillResourcesLoading || !!skillActionBusy} onclick={() => void loadSkillResources()}>{skillResourcesLoading ? 'Loading resources…' : 'Browse supporting resources'}</button>
                  {/if}
                </div>
                {#if loadedSkillInstructions}
                  <div class="skill-resources-panel">
                    <div class="section-toolbar"><span>SUPPORTING FILES · {skillResources.length}</span></div>
                    {#if skillResourcesError}<p class="skills-error" role="alert">{skillResourcesError}</p>{/if}
                    {#if skillResources.length}
                      <div class="skill-resource-list">
                        {#each skillResources as resource}
                          <button class="skill-resource-item" disabled={!!skillActionBusy} onclick={() => void openSkillResource(resource)}>
                            <span><strong>{resource.path}</strong><small>{resource.mediaType} · {resource.size.toLocaleString()} bytes</small></span>
                            <span>{skillActionBusy === 'resource:' + resource.path ? 'Reading…' : 'Open'}</span>
                          </button>
                        {/each}
                      </div>
                    {:else if !skillResourcesLoading && !skillResourcesError}
                      <p class="skills-manager-footnote">No supporting files are included in this package.</p>
                    {/if}
                    {#if selectedSkillResource}
                      <div class="skill-resource-preview">
                        <div class="section-toolbar"><span>{selectedSkillResource.path}</span><span>{selectedSkillResource.mediaType}</span></div>
                        {#if selectedSkillResource.encoding === 'utf-8'}
                          <pre class="skill-instructions">{selectedSkillResource.content}</pre>
                        {:else}
                          <p class="skills-manager-footnote">Binary resource loaded as base64 ({selectedSkillResource.content.length.toLocaleString()} encoded characters). It was not executed or rendered.</p>
                        {/if}
                      </div>
                    {/if}
                  </div>
                {/if}
              </div>
            {/if}
            {#if skillPreviewError}<p class="skills-error" role="alert">{skillPreviewError}</p>{/if}
            <p class="skills-manager-footnote">Instruction preview is inert. Marking a skill reviewed records the exact package checksum. Loading requires an enabled assignment and a matching checksum. Scripts are never executed and declared tools never grant permissions.</p>
          </div>
        </section>

      {:else if activePage === 'swarms'}
        <section class="content-page"><Swarms focusRunId={focusedSwarmRunId} /></section>

      {:else if activePage === 'workflows'}
        <Workflows />

      {:else if activePage === 'integrations'}
        <Integrations />

      {:else if activePage === 'models'}
        <section class="content-page">
          <div class="page-heading-row"><div><div class="eyebrow"><span></span> MODEL GATEWAY</div><h1>Models</h1><p>{pageMeta.models.description}</p></div><button class="primary-action" onclick={() => openProviderForm()}><Plus size={16} /> Add provider</button></div>
          <div class="model-overview">
            <div class="model-overview-main"><span class="panel-kicker">MODEL CATALOG</span><h2>One catalog, clear capability signals.</h2><p>Provider connectivity, model availability, pricing, quota, and capability support are represented separately.</p><div class="model-stat-row"><div><strong>{providers.filter((provider) => provider.enabled && providerConnection[provider.id]?.status === 'connected').length}</strong><small>Providers connected</small></div><div><strong>{providers.length}</strong><small>Configured providers</small></div><div><strong>{totalDiscoveredModels}</strong><small>Total models discovered</small></div></div></div>
            <div class="model-overview-side"><span class="status-dot"></span><strong>{providers.length ? 'Provider configuration' : 'No providers configured'}</strong><p>{providers.length ? 'Test connections to verify credentials and discover models.' : 'Add a provider to populate the model catalog.'}</p><button class="text-action" onclick={() => openProviderForm()}>{providers.length ? 'Add another provider' : 'Configure a provider'} <ArrowRight size={15} /></button></div>
          </div>
          <div class="section-toolbar">
            <span>RUNTIME CAPABILITY EVIDENCE <b>{capabilityEvidence.length}</b></span>
            <div class="section-toolbar-actions">
              <button class="subtle-button" disabled={capabilityEvidenceLoading} onclick={() => void loadCapabilityEvidence()}>{capabilityEvidenceLoading ? 'Refreshing…' : 'Refresh evidence'}</button>
            </div>
          </div>
          <div class="provider-card capability-evidence-card">
            <p class="model-catalog-note">These stored observations come only from real, user-requested agent tasks. They contain capability state and timestamps, not prompts or tool arguments. An observation is active only while the provider configuration and credential still match; Auto routing ignores older evidence. Clearing it does not change provider-owned declarations.</p>
            {#if capabilityEvidenceLoading && capabilityEvidence.length === 0}
              <div class="provider-empty compact-empty"><p>Loading local capability observations…</p></div>
            {:else if capabilityEvidence.length}
              <div class="provider-model-list">
                {#each capabilityEvidence as evidence}
                  {@const evidenceKey = capabilityEvidenceKey(evidence.providerId, evidence.modelId)}
                  <div class="provider-model-row capability-evidence-row">
                    <div class="provider-model-identity"><strong>{capabilityEvidenceProviderName(evidence.providerId)}</strong><small>{evidence.modelId}</small></div>
                    <div class="provider-model-facts">
                      <span><small>Operation</small><strong>{evidence.detail.operation} · {evidence.detail.direction}</strong></span>
                      <span><small>Recorded outcome</small><strong>{evidence.detail.verification === 'verified' ? 'Verified at observation' : 'Unsupported at observation'}</strong></span>
                      <span><small>Last observed</small><strong>{evidence.detail.lastObservedAt ? new Date(evidence.detail.lastObservedAt).toLocaleString() : 'Unknown'}</strong></span>
                    </div>
                    <div class="provider-model-actions"><button class="subtle-button danger-action" disabled={clearingCapabilityEvidence[evidenceKey]} onclick={() => void clearModelCapabilityEvidence(evidence)}>{clearingCapabilityEvidence[evidenceKey] ? 'Clearing…' : 'Clear evidence'}</button></div>
                  </div>
                {/each}
              </div>
            {:else}
              <div class="provider-empty compact-empty"><p>No runtime capability observations yet. Auto routing will learn only when an actual task returns reliable capability evidence.</p></div>
            {/if}
          </div>
          <div class="section-toolbar">
            <span>CONFIGURED PROVIDERS <b>{String(providers.length).padStart(2, '0')}</b></span>
            <div class="section-toolbar-actions">
              <button class="subtle-button" disabled={!providers.length || testingAllProviders || testingAllModels} onclick={() => void testAllProviders()}>{testingAllProviders ? 'Testing providers…' : 'Test all providers'}</button>
              <button class="subtle-button" disabled={testingAllProviders} onclick={() => void loadProviders()}>Refresh providers &amp; models</button>
            </div>
          </div>
          {#if testingAllProviders}
            <div class="batch-test-status"><div><strong>Testing provider connections sequentially</strong><span>{providerBatchProgress.completed} of {providerBatchProgress.total} · {providerBatchProgress.current}</span></div><button class="subtle-button" onclick={() => { cancelProviderBatchTesting = true; }}>Stop after current provider</button></div>
          {:else if providerBatchProgress.total}
            <p class="model-catalog-note">Provider batch {providerBatchProgress.current.toLowerCase()}. {providerBatchProgress.completed} of {providerBatchProgress.total} providers checked. Disabled providers are reported without sending a request.</p>
          {/if}
          {#if providers.length === 0}
            <div class="provider-empty"><strong>No providers yet</strong><p>Add an OpenAI-compatible endpoint to begin discovering models.</p><button class="primary-action" onclick={() => openProviderForm()}><Plus size={15} /> Add your first provider</button></div>
          {:else}
            <div class="provider-list">
              {#each providers as provider}
                <article class="provider-card">
                  <div class="provider-card-main"><span class="provider-mark"><Globe size={19} /></span><div class="provider-card-copy"><strong>{provider.name}</strong><small>{provider.id} · {provider.kind}</small><span>{provider.kind === 'cloudflare-workers-ai' ? 'Account ID: ' + (provider.cloudflareWorkersAI?.accountId ?? 'Not configured') : provider.baseUrl}</span></div><span class:provider-disabled={!provider.enabled} class="provider-state">{provider.enabled ? 'Enabled' : 'Disabled'}</span></div>
                  <div class="provider-card-meta"><span>{provider.hasCredential ? 'Credential saved' : 'No API key saved'}</span><span>{providerConnection[provider.id]?.message ?? 'Not tested this session'}</span></div>
                  <div class="provider-card-actions"><button class="subtle-button" disabled={testingAllProviders || testingAllModels || providerConnection[provider.id]?.status === 'checking'} onclick={() => void checkProvider(provider.id)}>{providerConnection[provider.id]?.status === 'checking' ? 'Testing…' : 'Test connection'}</button><button class="subtle-button" disabled={!provider.enabled || discoveringProviders[provider.id]} onclick={() => void discoverProviderModels(provider.id)}>{discoveringProviders[provider.id] ? 'Discovering…' : 'Refresh models'}</button><button class="subtle-button" disabled={provider.kind !== 'openai-compatible' && provider.kind !== 'cloudflare-workers-ai'} title={provider.kind !== 'openai-compatible' && provider.kind !== 'cloudflare-workers-ai' ? 'No editor is available for this provider type.' : undefined} onclick={() => openProviderForm(provider)}>Edit</button><button class="subtle-button" onclick={() => void toggleProvider(provider)}>{provider.enabled ? 'Disable' : 'Enable'}</button><button class="subtle-button danger-action" onclick={() => void removeProvider(provider)}>Remove</button></div>
                  <details class="provider-catalog">
                    <summary><span>Discovered models</span><b>{(providerModelsById[provider.id] ?? []).length}</b><small>{discoveringProviders[provider.id] ? 'Discovering…' : providerDiscoveryErrors[provider.id] || (provider.enabled ? 'Automatically refreshed' : 'Provider disabled')}</small></summary>
                    {#if discoveringProviders[provider.id]}
                      <div class="provider-empty compact-empty"><p>Retrieving this provider’s model catalog…</p></div>
                    {:else if providerDiscoveryErrors[provider.id]}
                      <div class="provider-empty compact-empty"><p>{providerDiscoveryErrors[provider.id]}</p><button class="subtle-button" onclick={() => void discoverProviderModels(provider.id)}>Retry discovery</button></div>
                    {:else if (providerModelsById[provider.id] ?? []).length}
                      <div class="provider-model-list">
                        {#each filteredModelsForProvider(provider.id) as model}
                          {@const key = modelKey(model)}
                          {@const testResult = modelTests[key]}
                          <div class="provider-model-row">
                            <div class="provider-model-identity"><strong>{model.name}</strong><small>{model.ref.id}</small></div>
                            <div class="provider-model-facts">
                              <span><small>Status</small><strong>{modelAvailabilityLabel(model)}</strong></span>
                              <span><small>Pricing</small><strong>{modelPricingLabel(model)}</strong></span>
                              <span><small>Capabilities</small><strong>{modelCapabilitiesLabel(model)}</strong></span>
                              <span><small>Tool support evidence</small><strong>{modelToolCallingEvidenceLabel(model)}</strong></span>
                              <span><small>Quota</small><strong>Not exposed</strong></span>
                              <span><small>Context window</small><strong>{model.contextWindow ? model.contextWindow.toLocaleString() + ' tokens' : 'Unknown'}</strong></span>
                            </div>
                            <div class="provider-model-actions"><button class="subtle-button" disabled={testingModels[key] || testingAllModels || !provider.enabled} onclick={() => void checkModel(model)}>{testingModels[key] ? 'Testing…' : testResult ? 'Retest model' : 'Test model'}</button></div>
                            {#if testResult}<p class="model-test-detail">{testResult.message}{#if testResult.testedAt} · {new Date(testResult.testedAt).toLocaleString()}{/if}{#if testResult.status === 'available' && (testResult.inputTokens || testResult.outputTokens)} · {testResult.inputTokens} in / {testResult.outputTokens} out tokens{/if}</p>{/if}
                          </div>
                        {/each}
                      </div>
                      {#if filteredModelsForProvider(provider.id).length === 0}<div class="provider-empty compact-empty"><p>No models match the current catalog filters.</p></div>{/if}
                    {:else}
                      <div class="provider-empty compact-empty"><p>No models discovered for this provider yet.</p></div>
                    {/if}
                  </details>
                </article>
              {/each}
            </div>
          {/if}
          <div class="section-toolbar">
            <span>MODEL CATALOG · {totalDiscoveredModels} DISCOVERED</span>
            <button class="subtle-button" disabled={!allEnabledModels.length || testingAllModels || testingAllProviders} onclick={() => void testAllModels()}>{testingAllModels ? 'Testing models…' : 'Test all discovered models'}</button>
          </div>
          <div class="model-catalog-tools">
            <input bind:value={modelSearchTerm} aria-label="Search discovered models" placeholder="Search model name or ID..." />
            <select bind:value={modelAvailabilityFilter} aria-label="Filter by availability">
              <option value="all">All availability</option><option value="available">Available</option><option value="unavailable">Unavailable</option><option value="unknown">Unknown availability</option>
            </select>
            <select bind:value={modelPricingFilter} aria-label="Filter by pricing">
              <option value="all">All pricing</option><option value="free">Free</option><option value="paid">Paid</option><option value="unknown">Unknown pricing</option>
            </select>
          </div>
          {#if testingAllModels}
            <div class="batch-test-status"><div><strong>Testing models sequentially</strong><span>{batchTestProgress.completed} of {batchTestProgress.total} · {batchTestProgress.current}</span></div><button class="subtle-button" onclick={() => { cancelBatchTesting = true; }}>Stop after current test</button></div>
          {:else if batchTestProgress.total}
            <p class="model-catalog-note">Batch test {batchTestProgress.current.toLowerCase()}. {batchTestProgress.completed} of {batchTestProgress.total} models processed.</p>
          {/if}
          <p class="model-catalog-note">Model tests send generation requests and may consume provider quota or incur charges. Batch testing runs sequentially. Pricing, quota, and capabilities remain unknown unless the provider or a trusted metadata source reports them.</p>
          <div class="section-toolbar"><span>CAPABILITY DIMENSIONS</span></div>
          <div class="capability-grid">
            <div><span class="capability-icon mint"><MessageSquare size={17} /></span><strong>Model capability</strong><p>What the model itself supports: text, images, files, or tool calling.</p></div>
            <div><span class="capability-icon blue"><Bot size={17} /></span><strong>Agent capability</strong><p>What the agent is configured and permitted to do.</p></div>
            <div><span class="capability-icon amber"><Cpu size={17} /></span><strong>Execution capability</strong><p>What the runtime and connected environment make possible.</p></div>
          </div>
        </section>
      {:else if activePage === 'activity'}
        <section class="content-page">
          <div class="page-heading-row"><div><div class="eyebrow"><span></span> LOCAL USAGE LEDGER</div><h1>Usage & Activity</h1><p>Includes recorded provider model tests and text-chat operations. Viewing this page reads the local ledger only and does not contact providers or consume inference tokens.</p></div><label class="usage-window-control"><span>PERIOD</span><select bind:value={usageWindow} onchange={() => void loadUsageOverview(usageWindow)}><option value="daily">Today</option><option value="monthly">This month</option><option value="lifetime">All time</option></select></label></div>
          {#if usageLoading}
            <div class="empty-state">Loading local usage records…</div>
          {:else if usageOverview}
            <div class="activity-summary usage-summary">
              <div><span>REQUESTS</span><strong>{usageOverview.totals.requests.toLocaleString()}</strong></div>
              <div><span>INPUT TOKENS</span><strong>{usageOverview.totals.inputTokens.toLocaleString()}</strong></div>
              <div><span>OUTPUT TOKENS</span><strong>{usageOverview.totals.outputTokens.toLocaleString()}</strong></div>
              <div><span>IMAGE OPERATIONS</span><strong>{usageOverview.totals.images.toLocaleString()}</strong></div>
              <div><span>AUDIO SECONDS</span><strong>{usageOverview.totals.audioSeconds.toLocaleString()}</strong></div>
              <div><span>VIDEO SECONDS</span><strong>{usageOverview.totals.videoSeconds.toLocaleString()}</strong></div>
              <div><span>COMPUTE SECONDS</span><strong>{(usageOverview.totals.computeMillis / 1000).toLocaleString()}</strong></div>
              <div><span>PROVIDER CREDITS</span><strong>{formatUnitTotals(usageOverview.totals.credits)}</strong></div>
              <div><span>REPORTED COST</span><strong>{formatUnitTotals(usageOverview.totals.costs)}</strong></div>
            </div>
            <div class="timeline-card">
              <div class="section-toolbar"><span>RECENT RECORDED OPERATIONS</span><span class="sample-label">{usageOverview.recentRecords.length} RECORDS SHOWN</span></div>
              {#if usageOverview.recentRecords.length}
                <div class="timeline-list">
                  {#each usageOverview.recentRecords as record}
                    <div class="timeline-item usage-record">
                      <span class="timeline-icon"><Activity size={17} /></span>
                      <div><strong>{record.operation} · {record.providerId}</strong><p>{record.modelId || 'No model ID'} · {record.source === 'actual' ? 'Provider-reported usage' : 'Estimated usage'} · {record.requests ?? 0} request(s)</p><small>{(record.inputTokens ?? 0).toLocaleString()} input / {(record.outputTokens ?? 0).toLocaleString()} output tokens</small></div>
                      <time>{new Date(record.occurredAt).toLocaleString()}</time>
                    </div>
                  {/each}
                </div>
              {:else}
                <div class="empty-state">No usage has been recorded for this period. Model catalog discovery and capability metadata checks do not create inference usage records.</div>
              {/if}
            </div>
            <p class="usage-footnote">Actual token totals are shown only when a provider reports them. Failed requests may retain estimates. Costs, provider credits, media duration, and compute are tracked separately when those values are available.</p>
          {:else}
            <div class="empty-state">Usage history is available when the desktop backend is running.</div>
          {/if}
        </section>

      {:else if activePage === 'settings'}
        <section class="content-page settings-page">
          <div class="page-heading-row"><div><div class="eyebrow"><span></span> PREFERENCES</div><h1>Settings</h1><p>{pageMeta.settings.description}</p></div></div>
          <div class="settings-layout">
            <div class="settings-nav">
              <button class="selected" onclick={() => document.getElementById('appearance-settings')?.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' })}><SlidersHorizontal size={16} /> Appearance</button>
              <button onclick={() => document.getElementById('routing-settings')?.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' })}><Sparkles size={16} /> Model routing</button>
              <button onclick={() => document.getElementById('execution-settings')?.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' })}><ShieldCheck size={16} /> Execution</button>
              <button onclick={() => { navigate('activity'); void loadUsageOverview(usageWindow); }}><Activity size={16} /> Usage</button>
              <button onclick={() => document.getElementById('update-settings')?.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' })}><ArrowUpRight size={16} /> Updates</button>
              <button onclick={() => document.getElementById('application-settings')?.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' })}><Settings size={16} /> Application</button>
            </div>
            <div class="settings-content">
              <div class="settings-section" id="appearance-settings"><span class="panel-kicker">APPEARANCE</span><h2>Interface preferences</h2><p>These preferences are stored locally in the application settings file.</p>
                <label class="setting-row"><span><strong>Compact layout</strong><small>Reduce spacing across cards and navigation.</small></span><input type="checkbox" checked={compactMode} onchange={(event) => updatePreference('compactMode', event.currentTarget.checked)} /></label>
                <label class="setting-row"><span><strong>Show interface hints</strong><small>Display helper text and explanatory labels.</small></span><input type="checkbox" checked={showHints} onchange={(event) => updatePreference('showHints', event.currentTarget.checked)} /></label>
                <label class="setting-row"><span><strong>Reduce motion</strong><small>Use simpler transitions throughout the interface.</small></span><input type="checkbox" checked={reduceMotion} onchange={(event) => updatePreference('reduceMotion', event.currentTarget.checked)} /></label>
              </div>
              <div class="settings-section" id="routing-settings">
                <span class="panel-kicker">MODEL SELECTION</span><h2>Default routing preference</h2>
                <p>Choose the ranking priority for future automatic model selection. This preference is saved now; chat continues using the provider and model you explicitly select until automatic routing is connected. Compatibility and usage policies will always take priority.</p>
                <label class="policy-field"><span><strong>Ranking preference</strong><small>New conversations inherit this setting unless they have an override.</small></span><select bind:value={routingPreference} disabled={routingPreferenceSaving}><option value="balance">Balance</option><option value="reliability">Reliability</option><option value="intelligence">Intelligence</option><option value="speed">Speed</option></select></label>
                <div class="policy-actions"><span>Stored locally as your global default.</span><button class="primary-action" disabled={!backendAvailable || routingPreferenceSaving} onclick={() => void saveRoutingPreference()}>{routingPreferenceSaving ? 'Saving…' : 'Save routing preference'}</button></div>
              </div>
              <div class="settings-section" id="execution-settings">
                <span class="panel-kicker">EXECUTION & SAFETY</span><h2>Global execution policy</h2>
                <p>Project and task policies may add restrictions, but cannot weaken these global limits. Chat requests and provider generation tests are checked against this policy before inference.</p>
                <label class="policy-field"><span><strong>Execution mode</strong><small>Choose how Agent Hub handles task execution.</small></span><select bind:value={executionPolicy.mode}><option value="automatic">Automatic</option><option value="approval">Approval-based</option><option value="manual">Manual</option></select></label>
                <label class="policy-field"><span><strong>Budget period</strong><small>Reset request and token ceilings over this period.</small></span><select bind:value={executionPolicy.budgetWindow}><option value="daily">Daily</option><option value="monthly">Monthly</option><option value="lifetime">Lifetime</option></select></label>
                <label class="policy-field"><span><strong>Maximum requests</strong><small>0 means unlimited. Applies to recorded provider requests.</small></span><input type="number" min="0" step="1" value={executionPolicy.maxRequests} oninput={(event) => updatePolicyNumber('maxRequests', event.currentTarget.value)} /></label>
                <label class="policy-field"><span><strong>Maximum tokens</strong><small>Combined input and output token ceiling. 0 means unlimited.</small></span><input type="number" min="0" step="1" value={executionPolicy.maxTokens} oninput={(event) => updatePolicyNumber('maxTokens', event.currentTarget.value)} /></label>
                <label class="setting-row"><span><strong>Allow external providers</strong><small>Permit operations that send requests to connected providers.</small></span><input type="checkbox" bind:checked={executionPolicy.allowExternalProviders} /></label>
                <label class="setting-row"><span><strong>Require approval for external data</strong><small>Pause before sending user/project data to an external provider.</small></span><input type="checkbox" bind:checked={executionPolicy.requireApprovalForExternalData} /></label>
                <label class="setting-row"><span><strong>Require approval for unknown costs</strong><small>Unknown pricing is never treated as free.</small></span><input type="checkbox" bind:checked={executionPolicy.requireApprovalForUnknownCost} /></label>
                <p class="usage-footnote">A hard currency ceiling is not exposed yet because current adapters do not provide reliable preflight cost estimates. Unknown pricing remains approval-gated and is never treated as free.</p>
                <div class="policy-actions"><span>Changes are saved to the local settings file.</span><button class="primary-action" disabled={!backendAvailable || policySaving} onclick={() => void saveExecutionPolicy()}>{policySaving ? 'Saving…' : 'Save execution policy'}</button></div>
                {#if executionPolicy.mode === 'manual'}<p class="policy-note">Manual mode currently blocks the automatic provider-test path. Full manual task orchestration will be connected with the task execution runtime.</p>{/if}
              </div>
              <div class="settings-section"><span class="panel-kicker">USAGE PROTECTION</span><h2>Usage ledger</h2><p>Usage is stored locally in an append-only ledger. Viewing usage does not send model requests.</p><div class="settings-meta"><span>Selected period</span><strong>{executionPolicy.budgetWindow}</strong></div><div class="settings-meta"><span>Requests recorded</span><strong>{usageOverview?.totals.requests.toLocaleString() ?? '—'}</strong></div><div class="settings-meta"><span>Tokens recorded</span><strong>{usageOverview ? (usageOverview.totals.inputTokens + usageOverview.totals.outputTokens).toLocaleString() : '—'}</strong></div><button class="subtle-button" onclick={() => { navigate('activity'); void loadUsageOverview(usageWindow); }}>Open usage dashboard <ArrowRight size={14} /></button></div>
              <div class="settings-section" id="update-settings">
                <span class="panel-kicker">SECURE DISTRIBUTION</span><h2>Application updates</h2>
                <p>Agent Hub checks the stable GitHub Release only when requested. Publisher signatures are verified before an installer can be downloaded or handed to the independent Windows update helper.</p>
                <div class="settings-meta"><span>Installed version</span><strong>{updateStatus.currentVersion}</strong></div>
                <div class="settings-meta"><span>Release channel</span><strong>Stable</strong></div>
                {#if updateStatus.latestVersion}<div class="settings-meta"><span>Latest verified version</span><strong>{updateStatus.latestVersion}</strong></div>{/if}
                {#if updateStatus.packageSize}<div class="settings-meta"><span>Installer size</span><strong>{formatBytes(updateStatus.packageSize)}</strong></div>{/if}
                {#if updateStatus.releaseNotes}<details class="update-release-notes"><summary>Release notes</summary><p>{updateStatus.releaseNotes}</p></details>{/if}
                <p class:project-error={updateStatus.state === 'error'} role={updateStatus.state === 'error' ? 'alert' : 'status'}>{updateStatus.message}</p>
                {#if updateStatus.state === 'downloading' || updateInstalling}
                  <div class="update-progress-track" aria-label="Installer download progress"><div class="update-progress-fill" style={'width:' + (updateProgress.total > 0 ? Math.min(100, updateProgress.downloaded / updateProgress.total * 100) : 0) + '%'}></div></div>
                  <small>{formatBytes(updateProgress.downloaded)} / {formatBytes(updateProgress.total)} · {updateProgress.bytesPerSecond > 0 ? formatBytes(updateProgress.bytesPerSecond) + '/s' : 'Calculating speed…'} · {formatUpdateETA(updateProgress.etaSeconds)}</small>
                {/if}
                <div class="policy-actions">
                  <span>{updateStatus.state === 'up-to-date' ? 'No update is required.' : 'Updates are never installed silently.'}</span>
                  <div class="project-detail-actions">
                    <button class="subtle-button" disabled={!backendAvailable || updateChecking || updateInstalling} onclick={() => void checkApplicationUpdates()}>{updateChecking ? 'Checking…' : 'Check for updates'}</button>
                    {#if updateStatus.canInstall}
                      <button class="primary-action" disabled={updateInstalling} onclick={() => void installApplicationUpdate()}>{updateInstalling ? 'Preparing…' : 'Download and install'}</button>
                    {/if}
                  </div>
                </div>
                <p class="usage-footnote">Updates remain disabled until the three production public signing keys are provisioned and embedded in the application. Unsigned testing releases are not offered here.</p>
              </div>
              <div class="settings-section" id="application-settings"><span class="panel-kicker">APPLICATION</span><div class="settings-meta"><span>Desktop framework</span><strong>Wails 3</strong></div><div class="settings-meta"><span>Frontend</span><strong>Svelte + TypeScript</strong></div><div class="settings-meta"><span>Current milestone</span><strong>Phase 9 · Secure distribution</strong></div></div>
            </div>
          </div>
        </section>
      {/if}
    </div>
  </main>
</div>

{#if helpOpen}
  <div class="overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget) helpOpen = false; }}>
    <div class="command-palette help-dialog" role="dialog" aria-modal="true" aria-label="Agent Hub help">
      <div class="command-input">
        <CircleHelp size={18} />
        <strong>Agent Hub help</strong>
        <button class="icon-button" aria-label="Close help" onclick={() => helpOpen = false}><X size={17} /></button>
      </div>
      <div class="help-content">
        <h3>Getting started</h3>
        <p><strong>Models:</strong> Add a provider in Models, save its credentials, and use Refresh models only when you want to update its catalog. Auto routing chooses among eligible models.</p>
        <p><strong>Projects:</strong> Use Projects to group conversations and execution history. Select a Project in Chat when you want to associate a conversation with it.</p>
        <p><strong>Agents and Swarms:</strong> Create reusable agent profiles, review their permissions, and inspect task or swarm history after execution.</p>
        <p><strong>Knowledge:</strong> Register a local Markdown Vault, scope it to a Project, then explicitly enable Knowledge retrieval when sending a message.</p>
        <div class="help-actions">
          <button class="command-result" onclick={() => { helpOpen = false; navigate('models'); }}><Cpu size={16} /><span>Open Models</span><ArrowUpRight size={14} /></button>
          <button class="command-result" onclick={() => { helpOpen = false; navigate('settings'); }}><Settings size={16} /><span>Open Settings</span><ArrowUpRight size={14} /></button>
          <a class="command-result" href="https://github.com/xBukoPie/Agent-Hub/tree/main/docs" target="_blank" rel="noreferrer"><BookOpen size={16} /><span>Read project documentation</span><ArrowUpRight size={14} /></a>
        </div>
      </div>
    </div>
  </div>
{/if}

{#if searchOpen}
  <div class="overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget) searchOpen = false; }}>
    <div class="command-palette" role="dialog" aria-modal="true" aria-label="Search workspace">
      <div class="command-input"><Search size={18} /><input bind:this={searchInput} bind:value={searchTerm} placeholder="Search pages and workspaces..." aria-label="Search pages" /><kbd>ESC</kbd><button class="icon-button" aria-label="Close search" onclick={() => searchOpen = false}><X size={17} /></button></div>
      <div class="command-results">
        <span class="menu-heading">{searchTerm ? 'SEARCH RESULTS' : 'NAVIGATION'}</span>
        {#each searchResults as item}
          {@const Icon = item.icon}
          <button class="command-result" onclick={() => navigate(item.id)}><Icon size={17} /><span>{item.label}</span><ArrowUpRight size={14} /></button>
        {/each}
        {#if searchResults.length === 0}<p class="no-results">No matching pages.</p>{/if}
      </div>
      <div class="command-footer"><span><kbd>Ctrl K</kbd> Open search</span><span><kbd>ESC</kbd> Close</span></div>
    </div>
  </div>
{/if}

{#if projectFormOpen}
  <div class="overlay provider-overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget && !projectFormBusy) projectFormOpen = false; }}>
    <div class="provider-dialog-shell" role="dialog" aria-modal="true" aria-labelledby="project-form-title">
      <form class="provider-dialog project-dialog" onsubmit={(event) => { event.preventDefault(); void saveProjectForm(); }}>
        <div class="provider-dialog-heading"><div><span class="panel-kicker">LOCAL WORKSPACE</span><h2 id="project-form-title">{editingProjectId ? 'Edit project' : 'Create project'}</h2><p>Project metadata is stored locally on this device.</p></div><button type="button" class="icon-button" aria-label="Close" disabled={projectFormBusy} onclick={() => projectFormOpen = false}><X size={17} /></button></div>
        <label>Project name<input bind:value={projectDraft.name} maxlength="120" required placeholder="e.g. Game prototype" disabled={projectFormBusy} /></label>
        <label>Description <span class="field-hint">Optional · Up to 2,000 characters</span><textarea bind:value={projectDraft.description} maxlength="2000" rows="4" placeholder="What is this project about?" disabled={projectFormBusy}></textarea></label>
        {#if projectsError}<p class="project-error" role="alert">{projectsError}</p>{/if}
        <div class="provider-dialog-actions"><button type="button" class="subtle-button" disabled={projectFormBusy} onclick={() => projectFormOpen = false}>Cancel</button><button type="submit" class="primary-action" disabled={projectFormBusy || !projectDraft.name.trim()}>{projectFormBusy ? 'Saving…' : editingProjectId ? 'Save changes' : 'Create project'}</button></div>
      </form>
    </div>
  </div>
{/if}

{#if activeProject}
  <div class="overlay provider-overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget && !projectAssociationBusy) { activeProject = null; projectAssociations = null; } }}>
    <div class="provider-dialog-shell" role="dialog" aria-modal="true" aria-labelledby="project-detail-title">
      <div class="provider-dialog project-dialog project-detail-dialog">
        <div class="provider-dialog-heading"><div><span class="panel-kicker">{activeProject.archivedAt ? 'ARCHIVED PROJECT' : 'PROJECT WORKSPACE'}</span><h2 id="project-detail-title">{activeProject.name}</h2><p>{activeProject.description || 'No description provided.'}</p></div><button class="icon-button" aria-label="Close project details" disabled={projectAssociationBusy} onclick={() => { activeProject = null; projectAssociations = null; }}><X size={17} /></button></div>
        {#if projectDetailLoading}
          <div class="project-detail-loading">Loading project references…</div>
        {:else if !projectAssociations}
          <p class="project-error" role="alert">{projectsError || 'Project references could not be loaded.'}</p>
        {:else}
          <section class="project-association-section">
            <div class="project-association-heading"><strong>Conversations</strong><span>{projectAssociations.conversationIds.length}</span></div>
            {#if projectAssociations.conversationIds.length === 0}<p class="project-association-empty">No conversations linked yet.</p>{:else}
              {#each projectAssociations.conversationIds as conversationId}
                {@const conversation = conversations.find((item) => item.id === conversationId)}
                <div class="project-association-row"><span>{conversation?.title ?? 'Conversation ' + conversationId.slice(0, 8)}</span><button class="subtle-button" disabled={projectAssociationBusy || !!activeProject.archivedAt} onclick={() => void unlinkConversationFromProject(conversationId)}>Remove</button></div>
              {/each}
            {/if}
            {#if !activeProject.archivedAt}
              <div class="project-link-row"><select bind:value={projectConversationSelection} aria-label="Select conversation to link"><option value="">Select a saved conversation</option>{#each unlinkedProjectConversations as conversation}<option value={conversation.id}>{conversation.title || 'Untitled conversation'}</option>{/each}</select><button class="subtle-button" disabled={!projectConversationSelection || projectAssociationBusy} onclick={() => void linkConversationToProject()}>Link</button></div>
            {/if}
          </section>
          <section class="project-association-section">
            <div class="project-association-heading"><strong>Media assets</strong><span>{projectAssociations.mediaAssetIds.length}</span></div>
            {#if projectAssociations.mediaAssetIds.length === 0}<p class="project-association-empty">No media assets linked yet.</p>{:else}
              {#each projectAssociations.mediaAssetIds as assetId}
                {@const asset = workspaceMediaAssets.find((item) => item.id === assetId)}
                <div class="project-association-row"><span>{asset?.name ?? 'Media asset ' + assetId.slice(0, 8)}</span><button class="subtle-button" disabled={projectAssociationBusy || !!activeProject.archivedAt} onclick={() => void unlinkMediaAssetFromProject(assetId)}>Remove</button></div>
              {/each}
            {/if}
            {#if !activeProject.archivedAt}
              <div class="project-link-row"><select bind:value={projectMediaSelection} aria-label="Select media asset to link"><option value="">Select a workspace media asset</option>{#each unlinkedProjectMediaAssets as asset}<option value={asset.id}>{asset.name}</option>{/each}</select><button class="subtle-button" disabled={!projectMediaSelection || projectAssociationBusy} onclick={() => void linkMediaAssetToProject()}>Link</button></div>
            {/if}
          </section>
          <section class="project-association-section">
            <div class="project-association-heading"><strong>Agent Tasks</strong><span>{projectExecutionAssociations?.agentTaskIds.length ?? 0}</span></div>
            {#if !projectExecutionAssociations}
              <p class="project-association-empty">Agent Task references could not be loaded.</p>
            {:else if projectExecutionAssociations.agentTaskIds.length === 0}
              <p class="project-association-empty">No Agent Tasks linked yet.</p>
            {:else}
              {#each projectExecutionAssociations.agentTaskIds as taskId}
                {@const task = projectAgentTaskHistory.find((item) => item.taskId === taskId)}
                <div class="project-association-row">
                  <span>{task ? task.agentName + ' · ' + task.status + ' · ' + task.task : 'Unavailable task · ' + taskId.slice(0, 8)}</span>
                  <div class="project-association-actions">
                    <button class="subtle-button" onclick={() => openProjectAgentTask(taskId)}>Open</button>
                    <button class="subtle-button" disabled={projectAssociationBusy || !!activeProject.archivedAt} onclick={() => void unlinkAgentTaskFromProject(taskId)}>Remove</button>
                  </div>
                </div>
              {/each}
            {/if}
            {#if !activeProject.archivedAt}
              <div class="project-link-row">
                <select bind:value={projectAgentTaskSelection} aria-label="Select Agent Task to link">
                  <option value="">Select saved Agent Task history</option>
                  {#each unlinkedProjectAgentTasks as task}
                    <option value={task.taskId}>{task.agentName} · {task.status} · {task.task}</option>
                  {/each}
                </select>
                <button class="subtle-button" disabled={!projectAgentTaskSelection || projectAssociationBusy} onclick={() => void linkAgentTaskToProject()}>Link</button>
              </div>
            {/if}
          </section>
          <section class="project-association-section">
            <div class="project-association-heading"><strong>Swarm Runs</strong><span>{projectExecutionAssociations?.swarmRunIds.length ?? 0}</span></div>
            {#if !projectExecutionAssociations}
              <p class="project-association-empty">Swarm Run references could not be loaded.</p>
            {:else if projectExecutionAssociations.swarmRunIds.length === 0}
              <p class="project-association-empty">No Swarm Runs linked yet.</p>
            {:else}
              {#each projectExecutionAssociations.swarmRunIds as runId}
                {@const run = projectSwarmRunHistory.find((item) => item.id === runId)}
                <div class="project-association-row">
                  <span>{run ? run.definitionName + ' · ' + run.status + ' · ' + run.id.slice(0, 8) : 'Unavailable run · ' + runId.slice(0, 8)}</span>
                  <div class="project-association-actions">
                    <button class="subtle-button" onclick={() => openProjectSwarmRun(runId)}>Open</button>
                    <button class="subtle-button" disabled={projectAssociationBusy || !!activeProject.archivedAt} onclick={() => void unlinkSwarmRunFromProject(runId)}>Remove</button>
                  </div>
                </div>
              {/each}
            {/if}
            {#if !activeProject.archivedAt}
              <div class="project-link-row">
                <select bind:value={projectSwarmRunSelection} aria-label="Select Swarm Run to link">
                  <option value="">Select saved Swarm Run history</option>
                  {#each unlinkedProjectSwarmRuns as run}
                    <option value={run.id}>{run.definitionName} · {run.status} · {run.id.slice(0, 8)}</option>
                  {/each}
                </select>
                <button class="subtle-button" disabled={!projectSwarmRunSelection || projectAssociationBusy} onclick={() => void linkSwarmRunToProject()}>Link</button>
              </div>
            {/if}
          </section>
        {/if}
        <section class="project-association-section">
          <div class="project-association-heading"><strong>Vault access</strong><span>LOCAL</span></div>
          <p class="project-association-empty">Manage this Project's registered Vaults and choose exactly which folders or Markdown notes it may read. Access is denied until scopes are explicitly selected.</p>
          <button class="subtle-button" onclick={() => { knowledgeProjectId = activeProject!.id; activeProject = null; projectAssociations = null; navigate('knowledge'); }}>Manage Vault access <ArrowRight size={14} /></button>
        </section>
        <div class="provider-dialog-actions project-detail-actions">
          {#if activeProject.archivedAt}
            <button class="subtle-button" disabled={projectAssociationBusy} onclick={() => void restoreWorkspaceProject(activeProject!)}>Restore</button>
            <button class="subtle-button project-delete-action" disabled={projectAssociationBusy} onclick={() => void permanentlyDeleteProject()}>Delete permanently</button>
          {:else}
            <button class="subtle-button" disabled={projectAssociationBusy} onclick={() => openProjectForm(activeProject!)}>Edit</button>
            <button class="subtle-button" disabled={projectAssociationBusy} onclick={() => void archiveWorkspaceProject(activeProject!)}>Archive</button>
          {/if}
          <button class="primary-action" onclick={() => { activeProject = null; projectAssociations = null; }}>Done</button>
        </div>
      </div>
    </div>
  </div>
{/if}

{#if providerFormOpen}
  <div class="overlay provider-overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget && !providerFormBusy) providerFormOpen = false; }}>
    <div class="provider-dialog-shell" role="dialog" aria-modal="true" aria-labelledby="provider-dialog-title">
      <form class="provider-dialog" onsubmit={(event) => { event.preventDefault(); void saveProviderForm(); }}>
      <div class="provider-dialog-heading"><div><span class="panel-kicker">MODEL GATEWAY</span><h2 id="provider-dialog-title">{editingProviderId ? 'Edit provider' : 'Add provider'}</h2><p>{providerDraft.kind === 'cloudflare-workers-ai' ? 'Connect directly to your Cloudflare Workers AI account.' : 'Configure an OpenAI-compatible API endpoint.'}</p></div><button type="button" class="icon-button" aria-label="Close" disabled={providerFormBusy} onclick={() => providerFormOpen = false}><X size={17} /></button></div>
      <label>Provider ID<input bind:value={providerDraft.id} placeholder="my-provider" required pattern="[a-zA-Z0-9][a-zA-Z0-9._-]*" disabled={editingProviderId.length > 0} /></label>
      <label>Display name<input bind:value={providerDraft.name} placeholder="My AI Provider" required maxlength="120" /></label>
      <label>Provider type
        <select bind:value={providerDraft.kind} disabled={editingProviderId.length > 0}>
          <option value="openai-compatible">OpenAI-compatible API</option>
          <option value="cloudflare-workers-ai">Cloudflare Workers AI</option>
        </select>
        {#if editingProviderId}<span class="field-hint">Provider type cannot be changed after creation.</span>{/if}
      </label>
      {#if providerDraft.kind === 'cloudflare-workers-ai'}
        <label>Cloudflare Account ID<input bind:value={providerDraft.accountId} oninput={(event) => { const input = event.currentTarget as HTMLInputElement; providerDraft.accountId = input.value.replace(/[\s\u200B-\u200D\uFEFF]/g, ''); input.value = providerDraft.accountId; }} placeholder="32-character hexadecimal Account ID" required /></label>
        <label>Cloudflare API token <span class="field-hint">Use a Cloudflare API token with Workers AI Read or Workers AI Write permission. Leave blank to keep the existing token.</span><input bind:value={providerApiKey} type="password" autocomplete="new-password" placeholder="Enter Cloudflare API token" /></label>
      {:else}
        <label>API base URL<input bind:value={providerDraft.baseUrl} placeholder="https://api.example.com/v1" required type="url" /></label>
        <label>API key <span class="field-hint">Optional for local or unauthenticated endpoints. Leave blank to keep the existing credential.</span><input bind:value={providerApiKey} type="password" autocomplete="new-password" placeholder="Enter API key" /></label>
      {/if}
      <label class="provider-enabled-field"><input type="checkbox" bind:checked={providerDraft.enabled} /> Enable this provider</label>
      {#if providerError}<p class="provider-form-error" role="alert">{providerError}</p>{/if}
      <div class="provider-dialog-actions"><button type="button" class="subtle-button" disabled={providerFormBusy} onclick={() => providerFormOpen = false}>Cancel</button><button type="submit" class="primary-action" disabled={providerFormBusy}>{providerFormBusy ? 'Saving…' : 'Save provider'}</button></div>
      <p class="provider-security-note"><LockKeyhole size={13} /> Credentials are stored in Windows Credential Manager, not in provider configuration.</p>
      </form>
    </div>
  </div>
{/if}
{#if notice}
  <div class="toast" role="status"><span class="toast-mark"><Check size={14} /></span><span>{notice}</span><button aria-label="Dismiss notification" onclick={() => notice = ''}><X size={14} /></button></div>
{/if}
