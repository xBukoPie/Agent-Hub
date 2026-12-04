import { Call, Events } from '@wailsio/runtime';

export type RoutingPreference = 'reliability' | 'intelligence' | 'speed' | 'balance';

export type Appearance = {
  compactMode: boolean;
  showHints: boolean;
  reduceMotion: boolean;
};

export type ExecutionPolicy = {
  mode: 'automatic' | 'approval' | 'manual';
  budgetWindow: 'lifetime' | 'daily' | 'monthly';
  allowExternalProviders: boolean;
  requireApprovalForExternalData: boolean;
  requireApprovalForUnknownCost: boolean;
  maxEstimatedCost?: { amount: number; unit: string };
  maxRequests: number;
  maxTokens: number;
};

export type UsageRecord = {
  id: string;
  occurredAt: string;
  providerId: string;
  modelId?: string;
  operation: string;
  source: 'estimate' | 'actual';
  requests?: number;
  inputTokens?: number;
  outputTokens?: number;
  images?: number;
  audioSeconds?: number;
  videoSeconds?: number;
  computeMillis?: number;
  credits?: number;
  creditUnit?: string;
  cost?: { amount: number; unit: string };
};

export type UsageOverview = {
  window: 'lifetime' | 'daily' | 'monthly';
  periodStart?: string;
  periodEnd: string;
  totals: {
    requests: number;
    inputTokens: number;
    outputTokens: number;
    images: number;
    audioSeconds: number;
    videoSeconds: number;
    computeMillis: number;
    credits: Record<string, number> | null;
    costs: Record<string, number> | null;
  };
  recentRecords: UsageRecord[];
};

export type Health = {
  status: string;
  timestamp: string;
};

export type SkillScope = 'global' | 'agent';
export type SkillTrust = 'unreviewed' | 'reviewed' | 'blocked';
export type InstalledSkill = {
  metadata: {
    name: string;
    description: string;
    license?: string;
    compatibility?: string;
    metadata?: Record<string, string>;
    allowedTools?: string[];
  };
  scope: SkillScope;
  agentId?: string;
  root: string;
  source?: string;
  version?: string;
  revision?: string;
  checksum?: string;
  trust: SkillTrust;
  installedAt: string;
  updatedAt?: string;
  pendingUpdate?: { baseChecksum: string; checksum: string; revision: string; stagedAt: string };
};
export type SkillPreview = {
  metadata: InstalledSkill['metadata'];
  scope: SkillScope;
  agentId?: string;
  trust: SkillTrust;
  instructions: string;
  checksum: string;
};

export type SkillInstructions = {
  metadata: InstalledSkill['metadata'];
  scope: SkillScope;
  agentId?: string;
  instructions: string;
  checksum: string;
};

export type SkillUpdateFileChange = {
  path: string;
  status: 'added' | 'removed' | 'modified';
  hadOld: boolean;
  hasNew: boolean;
  oldSize?: number;
  newSize?: number;
  oldText?: string;
  newText?: string;
  textOmitted?: boolean;
};

export type SkillUpdatePreview = {
  metadata: InstalledSkill['metadata'];
  proposedMetadata: InstalledSkill['metadata'];
  scope: SkillScope;
  agentId?: string;
  currentInstructions: string;
  proposedInstructions: string;
  currentChecksum: string;
  checksum: string;
  revision: string;
  stagedAt: string;
  files: SkillUpdateFileChange[];
};

export type AgentSkillAssignments = {
  agentId: string;
  globalEnabled?: Record<string, boolean>;
  localEnabled?: Record<string, boolean>;
};

const skillService = 'github.com/xBukoPie/Agent-Hub/internal/skillservice.Service';

export async function importSkillFromZIP(archivePath: string, scope: SkillScope, agentId: string): Promise<InstalledSkill> {
  return await Call.ByName(`${skillService}.ImportSkillFromZIP`, archivePath, scope, agentId) as InstalledSkill;
}

export async function importSkillFromGitHub(repositoryURL: string, ref: string, scope: SkillScope, agentId: string): Promise<InstalledSkill> {
  return await Call.ByName(`${skillService}.ImportSkillFromGitHub`, repositoryURL, ref, scope, agentId) as InstalledSkill;
}

export async function stageSkillUpdate(agentId: string, scope: SkillScope, skillName: string): Promise<SkillUpdatePreview> {
  return await Call.ByName(`${skillService}.StageSkillUpdate`, agentId, scope, skillName) as SkillUpdatePreview;
}

export async function getStagedSkillUpdate(agentId: string, scope: SkillScope, skillName: string): Promise<SkillUpdatePreview> {
  return await Call.ByName(`${skillService}.GetStagedSkillUpdate`, agentId, scope, skillName) as SkillUpdatePreview;
}

export async function applyStagedSkillUpdate(agentId: string, scope: SkillScope, skillName: string, checksum: string): Promise<InstalledSkill> {
  return await Call.ByName(`${skillService}.ApplyStagedSkillUpdate`, agentId, scope, skillName, checksum) as InstalledSkill;
}

export async function discardStagedSkillUpdate(agentId: string, scope: SkillScope, skillName: string): Promise<void> {
  await Call.ByName(`${skillService}.DiscardStagedSkillUpdate`, agentId, scope, skillName);
}

export async function uninstallSkill(agentId: string, scope: SkillScope, skillName: string): Promise<void> {
  await Call.ByName(`${skillService}.UninstallSkill`, agentId, scope, skillName);
}
export async function installSkillFromDirectory(sourcePath: string, scope: SkillScope, agentId: string): Promise<InstalledSkill> {
  return await Call.ByName(`${skillService}.InstallSkillFromDirectory`, sourcePath, scope, agentId) as InstalledSkill;
}

export async function refreshSkills(): Promise<InstalledSkill[]> {
  return await Call.ByName(`${skillService}.RefreshSkills`) as InstalledSkill[];
}

export async function listInstalledSkills(): Promise<InstalledSkill[]> {
  return await Call.ByName(`${skillService}.ListInstalledSkills`) as InstalledSkill[];
}

export async function getAgentSkillAssignments(agentId: string): Promise<AgentSkillAssignments> {
  return await Call.ByName(`${skillService}.GetAgentSkillAssignments`, agentId) as AgentSkillAssignments;
}

export async function getAgentSkills(agentId: string): Promise<InstalledSkill[]> {
  return await Call.ByName(`${skillService}.GetAgentSkills`, agentId) as InstalledSkill[];
}

export async function setGlobalSkillEnabled(agentId: string, skillName: string, enabled: boolean): Promise<AgentSkillAssignments> {
  return await Call.ByName(`${skillService}.SetGlobalSkillEnabled`, agentId, skillName, enabled) as AgentSkillAssignments;
}

export async function setAgentSkillEnabled(agentId: string, skillName: string, enabled: boolean): Promise<AgentSkillAssignments> {
  return await Call.ByName(`${skillService}.SetAgentSkillEnabled`, agentId, skillName, enabled) as AgentSkillAssignments;
}

export async function previewSkillInstructions(agentId: string, scope: SkillScope, skillName: string): Promise<SkillPreview> {
  return await Call.ByName(`${skillService}.PreviewSkillInstructions`, agentId, scope, skillName) as SkillPreview;
}

export async function markSkillReviewed(agentId: string, scope: SkillScope, skillName: string, checksum: string): Promise<InstalledSkill> {
  return await Call.ByName(`${skillService}.MarkSkillReviewed`, agentId, scope, skillName, checksum) as InstalledSkill;
}

export async function loadSkillInstructions(agentId: string, scope: SkillScope, skillName: string): Promise<SkillInstructions> {
  return await Call.ByName(`${skillService}.LoadSkillInstructions`, agentId, scope, skillName) as SkillInstructions;
}

const service = 'github.com/xBukoPie/Agent-Hub/internal/appservice.Service';

export async function getHealth(): Promise<Health> {
  return await Call.ByName(`${service}.GetHealth`) as Health;
}

export async function getAppearance(): Promise<Appearance> {
  return await Call.ByName(`${service}.GetAppearance`) as Appearance;
}

export async function getRoutingPreference(): Promise<RoutingPreference> {
  return await Call.ByName(`${service}.GetRoutingPreference`) as RoutingPreference;
}

export async function updateRoutingPreference(preference: RoutingPreference): Promise<RoutingPreference> {
  return await Call.ByName(`${service}.UpdateRoutingPreference`, preference) as RoutingPreference;
}

export async function updateAppearance(appearance: Appearance): Promise<Appearance> {
  return await Call.ByName(`${service}.UpdateAppearance`, appearance) as Appearance;
}

const providerService = 'github.com/xBukoPie/Agent-Hub/internal/providerservice.Service';

export async function getExecutionPolicy(): Promise<ExecutionPolicy> {
  return await Call.ByName(`${providerService}.GetExecutionPolicy`) as ExecutionPolicy;
}

export async function updateExecutionPolicy(policy: ExecutionPolicy): Promise<ExecutionPolicy> {
  return await Call.ByName(`${providerService}.UpdateExecutionPolicy`, policy) as ExecutionPolicy;
}

export async function getUsageOverview(window: 'lifetime' | 'daily' | 'monthly'): Promise<UsageOverview> {
  return await Call.ByName(`${providerService}.GetUsageOverview`, window) as UsageOverview;
}

const credentialService = 'github.com/xBukoPie/Agent-Hub/internal/credentialservice.Service';

// These methods manage credential metadata and write/delete operations.
// Secret values are never returned to the frontend after saving.
export async function saveProviderCredential(providerId: string, secret: string): Promise<void> {
  await Call.ByName(`${credentialService}.SaveProviderCredential`, providerId, secret);
}

export async function hasProviderCredential(providerId: string): Promise<boolean> {
  return await Call.ByName(`${credentialService}.HasProviderCredential`, providerId) as boolean;
}

export async function deleteProviderCredential(providerId: string): Promise<void> {
  await Call.ByName(`${credentialService}.DeleteProviderCredential`, providerId);
}


export type ProviderInfo = {
  id: string;
  name: string;
  baseUrl: string;
  enabled: boolean;
  hasCredential: boolean;
  kind: string;
  cloudflareWorkersAI?: { accountId: string };
};

export type CapabilityEvidenceDetail = {
  operation: string;
  direction: 'input' | 'output';
  modality: string;
  verification: 'unknown' | 'declared' | 'verified' | 'unsupported' | 'stale';
  source: 'provider-api' | 'provider-docs' | 'adapter' | 'user' | 'runtime';
  lastObservedAt?: string;
};

export type CapabilityEvidence = {
  providerId: string;
  modelId: string;
  detail: CapabilityEvidenceDetail;
};

export type ProviderModel = {
  ref: { providerId: string; id: string };
  name: string;
  description?: string;
  capabilities: {
    textInput: boolean;
    textOutput: boolean;
    imageInput: boolean;
    audioInput: boolean;
    audioOutput: boolean;
    toolCalling: boolean;
    structuredOutput: boolean;
  };
  capabilitiesKnown: boolean;
  capabilityDetails?: CapabilityEvidenceDetail[];
  status?: 'listed' | 'ready' | 'paid' | 'exhausted' | 'unavailable' | 'temporary_error';
  availability: 'unknown' | 'available' | 'unavailable';
  pricing: {
    status: 'unknown' | 'free' | 'paid';
    currency?: string;
    inputPerMillion?: number;
    outputPerMillion?: number;
  };
  contextWindow?: number;
  maxOutputTokens?: number;
};

export type ProviderConnectionResult = {
  providerId: string;
  status: string;
  message: string;
  modelCount: number;
};

export type ModelTestResult = {
  providerId: string;
  modelId: string;
  status: 'available' | 'unavailable' | 'authentication_required' | 'rate_limited' | 'disabled' | 'not_found' | 'approval_required' | 'blocked' | 'error';
  availability: 'unknown' | 'available' | 'unavailable';
  message: string;
  testedAt: string;
  inputTokens: number;
  outputTokens: number;
};

export async function listProviders(): Promise<ProviderInfo[]> {
  return await Call.ByName(`${providerService}.ListProviders`) as ProviderInfo[];
}

export async function saveProvider(provider: {
  id: string;
  name: string;
  kind: 'openai-compatible' | 'cloudflare-workers-ai';
  baseUrl?: string;
  cloudflareWorkersAI?: { accountId: string };
  enabled: boolean;
}): Promise<ProviderInfo> {
  return await Call.ByName(`${providerService}.SaveProvider`, provider) as ProviderInfo;
}

export async function setProviderEnabled(providerId: string, enabled: boolean): Promise<void> {
  await Call.ByName(`${providerService}.SetProviderEnabled`, providerId, enabled);
}

export async function deleteProvider(providerId: string): Promise<void> {
  await Call.ByName(`${providerService}.DeleteProvider`, providerId);
}

export async function testProviderConnection(providerId: string): Promise<ProviderConnectionResult> {
  return await Call.ByName(`${providerService}.TestProviderConnection`, providerId) as ProviderConnectionResult;
}

export async function listProviderModels(providerId: string): Promise<ProviderModel[]> {
  return await Call.ByName(`${providerService}.ListProviderModels`, providerId) as ProviderModel[];
}

export async function refreshProviderModels(providerId: string): Promise<ProviderModel[]> {
  return await Call.ByName(`${providerService}.RefreshProviderModels`, providerId) as ProviderModel[];
}

export async function testProviderModel(providerId: string, modelId: string, consent: boolean): Promise<ModelTestResult> {
  return await Call.ByName(`${providerService}.TestProviderModel`, providerId, modelId, consent) as ModelTestResult;
}

export async function listCapabilityEvidence(): Promise<CapabilityEvidence[]> {
  return await Call.ByName(`${providerService}.ListCapabilityEvidence`) as CapabilityEvidence[];
}

export async function clearCapabilityEvidence(providerId: string, modelId: string): Promise<void> {
  await Call.ByName(`${providerService}.ClearCapabilityEvidence`, providerId, modelId);
}


export type ImageAttachment = { name: string; mimeType: string; dataUrl: string };
export type MediaAssetReference = {
  id: string;
  name: string;
  mimeType: string;
  kind: 'audio' | 'video';
  sizeBytes: number;
  sha256: string;
  createdAt: string;
};
export type MediaAssetContent = {
  asset: {
    id: string;
    originalName: string;
    mimeType: string;
    kind: string;
    sizeBytes: number;
    sha256: string;
    createdAt: string;
  };
  data: string;
};

export type ConversationMessage = {
  id: string;
  role: 'user' | 'assistant' | 'system';
  content: string;
  attachments?: ImageAttachment[];
  mediaAssets?: MediaAssetReference[];
  createdAt: string;
  providerId?: string;
  modelId?: string;
  inputTokens?: number;
  outputTokens?: number;
  streaming?: boolean;
  incomplete?: boolean;
};

export type ConversationSummary = {
  id: string;
  title: string;
  createdAt: string;
  updatedAt: string;
  providerId?: string;
  modelId?: string;
  routingPreference?: RoutingPreference;
};

export type Conversation = ConversationSummary & {
  messages: ConversationMessage[];
};

export type SendMessageResult = {
  status: 'generated' | 'approval_required' | 'blocked' | 'error' | 'not_found' | 'cancelled';
  message: string;
  partialText?: string;
  selectedProviderId?: string;
  selectedModelId?: string;
  conversation: Conversation;
};

const chatService = 'github.com/xBukoPie/Agent-Hub/internal/chatservice.Service';

export async function listConversations(): Promise<ConversationSummary[]> {
  return await Call.ByName(`${chatService}.ListConversations`) as ConversationSummary[];
}

export async function getConversation(id: string): Promise<Conversation> {
  return await Call.ByName(`${chatService}.GetConversation`, id) as Conversation;
}

export async function setConversationRoutingPreference(id: string, preference: RoutingPreference | ''): Promise<Conversation> {
  return await Call.ByName(`${chatService}.SetRoutingPreference`, id, preference) as Conversation;
}

export async function renameConversation(id: string, title: string): Promise<Conversation> {
  return await Call.ByName(`${chatService}.RenameConversation`, id, title) as Conversation;
}

export async function deleteConversation(id: string): Promise<void> {
  await Call.ByName(`${chatService}.DeleteConversation`, id);
}

export async function sendChatMessageWithKnowledge(
  requestId: string,
  conversationId: string,
  providerId: string,
  modelId: string,
  content: string,
  attachments: ImageAttachment[],
  mediaAssets: MediaAssetReference[],
  consent: boolean,
  pinnedProviderId: string,
  pinnedModelId: string,
  knowledgeProjectId: string,
  knowledgeQuery: string
): Promise<SendMessageResult> {
  return await Call.ByName(
    `${chatService}.SendMessageWithKnowledge`,
    requestId,
    conversationId,
    providerId,
    modelId,
    content,
    attachments,
    mediaAssets,
    consent,
    pinnedProviderId,
    pinnedModelId,
    knowledgeProjectId,
    knowledgeQuery
  ) as SendMessageResult;
}

export async function sendChatMessage(
  requestId: string,
  conversationId: string,
  providerId: string,
  modelId: string,
  content: string,
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(
    `${chatService}.SendMessage`,
    requestId,
    conversationId,
    providerId,
    modelId,
    content,
    consent
  ) as SendMessageResult;
}


export async function sendChatMessageWithAttachments(
  requestId: string,
  conversationId: string,
  providerId: string,
  modelId: string,
  content: string,
  attachments: ImageAttachment[],
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(
    `${chatService}.SendMessageWithAttachments`,
    requestId,
    conversationId,
    providerId,
    modelId,
    content,
    attachments,
    consent
  ) as SendMessageResult;
}

export async function sendAutoChatMessageWithAttachments(
  requestId: string,
  conversationId: string,
  pinnedProviderId: string,
  pinnedModelId: string,
  content: string,
  attachments: ImageAttachment[],
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(
    `${chatService}.SendMessageAutoWithAttachments`,
    requestId,
    conversationId,
    pinnedProviderId,
    pinnedModelId,
    content,
    attachments,
    consent
  ) as SendMessageResult;
}

export async function importMediaAsset(name: string, mimeType: string, kind: 'audio' | 'video', base64Data: string): Promise<MediaAssetReference> {
  return await Call.ByName(`${chatService}.ImportMediaAsset`, name, mimeType, kind, base64Data) as MediaAssetReference;
}

export async function getMediaAssetContent(id: string): Promise<MediaAssetContent> {
  return await Call.ByName(`${chatService}.GetMediaAssetContent`, id) as MediaAssetContent;
}

export async function listMediaAssets(): Promise<MediaAssetReference[]> {
  return await Call.ByName(`${chatService}.ListMediaAssets`) as MediaAssetReference[];
}

export async function deleteMediaAsset(id: string): Promise<void> {
  await Call.ByName(`${chatService}.DeleteMediaAsset`, id);
}

export async function sendChatMessageWithMediaAssets(
  requestId: string,
  conversationId: string,
  providerId: string,
  modelId: string,
  content: string,
  mediaAssets: MediaAssetReference[],
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(`${chatService}.SendMessageWithMediaAssets`, requestId, conversationId, providerId, modelId, content, mediaAssets, consent) as SendMessageResult;
}

export async function sendAutoChatMessageWithMediaAssets(
  requestId: string,
  conversationId: string,
  pinnedProviderId: string,
  pinnedModelId: string,
  content: string,
  mediaAssets: MediaAssetReference[],
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(`${chatService}.SendMessageAutoWithMediaAssets`, requestId, conversationId, pinnedProviderId, pinnedModelId, content, mediaAssets, consent) as SendMessageResult;
}

export async function sendChatMessageWithAttachmentsAndMediaAssets(
  requestId: string,
  conversationId: string,
  providerId: string,
  modelId: string,
  content: string,
  attachments: ImageAttachment[],
  mediaAssets: MediaAssetReference[],
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(`${chatService}.SendMessageWithAttachmentsAndMediaAssets`, requestId, conversationId, providerId, modelId, content, attachments, mediaAssets, consent) as SendMessageResult;
}

export async function sendAutoChatMessageWithAttachmentsAndMediaAssets(
  requestId: string,
  conversationId: string,
  pinnedProviderId: string,
  pinnedModelId: string,
  content: string,
  attachments: ImageAttachment[],
  mediaAssets: MediaAssetReference[],
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(`${chatService}.SendMessageAutoWithAttachmentsAndMediaAssets`, requestId, conversationId, pinnedProviderId, pinnedModelId, content, attachments, mediaAssets, consent) as SendMessageResult;
}

export async function sendAutoChatMessage(
  requestId: string,
  conversationId: string,
  pinnedProviderId: string,
  pinnedModelId: string,
  content: string,
  consent: boolean
): Promise<SendMessageResult> {
  return await Call.ByName(
    `${chatService}.SendMessageAuto`,
    requestId,
    conversationId,
    pinnedProviderId,
    pinnedModelId,
    content,
    consent
  ) as SendMessageResult;
}

export async function cancelChatMessage(requestId: string): Promise<boolean> {
  return await Call.ByName(`${chatService}.CancelMessage`, requestId) as boolean;
}


export type AgentProfile = {
  id: string;
  name: string;
  description?: string;
  instructions?: string;
  providerId?: string;
  modelId?: string;
  skillNames?: string[];
  createdAt: string;
  updatedAt: string;
};

const agentProfileService = 'github.com/xBukoPie/Agent-Hub/internal/agentruntime.ProfileService';

export async function listAgentProfiles(): Promise<AgentProfile[]> {
  return await Call.ByName(`${agentProfileService}.ListAgentProfiles`) as AgentProfile[];
}

export async function getAgentProfile(agentId: string): Promise<AgentProfile> {
  return await Call.ByName(`${agentProfileService}.GetAgentProfile`, agentId) as AgentProfile;
}

export async function saveAgentProfile(profile: Omit<AgentProfile, 'createdAt' | 'updatedAt'>): Promise<AgentProfile> {
  return await Call.ByName(`${agentProfileService}.SaveAgentProfile`, profile) as AgentProfile;
}

export async function deleteAgentProfile(agentId: string): Promise<void> {
  await Call.ByName(`${agentProfileService}.DeleteAgentProfile`, agentId);
}


export type ProfileTaskInput = {
  taskId: string;
  agentId: string;
  task: string;
  providerId?: string;
  modelId?: string;
  consent: boolean;
  auto?: boolean;
  knowledgeProjectId?: string;
  knowledgeQuery?: string;
};

export type ToolExecutionSummary = {
  toolId: string;
  executionId?: string;
  status: string;
  durationMillis?: number;
};

export type AgentTaskResult = {
  taskId: string;
  agentId: string;
  agentName: string;
  providerId: string;
  modelId: string;
  status: 'generated' | 'approval_required' | 'blocked' | 'error' | 'cancelled' | string;
  message: string;
  output?: string;
  partialOutput?: string;
  skills: Array<{
    name: string;
    source?: string;
    version?: string;
    revision?: string;
    checksum: string;
  }>;
  inputTokens?: number;
  outputTokens?: number;
  startedAt: string;
  finishedAt: string;
  toolExecutions?: ToolExecutionSummary[];
  pendingToolApproval?: {
    toolId: string;
    toolName: string;
    description: string;
    arguments: string;
  };
};

const agentProfileTaskService = 'github.com/xBukoPie/Agent-Hub/internal/agentruntime.ProfileTaskService';

export async function runProfileTask(input: ProfileTaskInput): Promise<AgentTaskResult> {
  return await Call.ByName(`${agentProfileTaskService}.RunProfileTask`, input) as AgentTaskResult;
}

export async function cancelProfileTask(taskId: string): Promise<boolean> {
  return await Call.ByName(`${agentProfileTaskService}.CancelProfileTask`, taskId) as boolean;
}

export async function approveToolTask(taskId: string): Promise<AgentTaskResult> {
  return await Call.ByName(`${agentProfileTaskService}.ApproveToolTask`, taskId) as AgentTaskResult;
}

export async function rejectToolTask(taskId: string): Promise<AgentTaskResult> {
  return await Call.ByName(`${agentProfileTaskService}.RejectToolTask`, taskId) as AgentTaskResult;
}


export type TaskHistoryEvent = {
  id: number;
  status: string;
  message: string;
  occurredAt: string;
};

export type TaskHistorySummary = {
  taskId: string;
  agentId: string;
  agentName: string;
  providerId: string;
  modelId: string;
  task: string;
  status: string;
  message: string;
  inputTokens: number;
  outputTokens: number;
  createdAt: string;
  updatedAt: string;
  startedAt: string;
  finishedAt?: string;
};

export type TaskHistoryRecord = TaskHistorySummary & {
  output?: string;
  partialOutput?: string;
  skills: AgentTaskResult['skills'];
  toolExecutions: ToolExecutionSummary[];
  events: TaskHistoryEvent[];
};

const taskHistoryService = 'github.com/xBukoPie/Agent-Hub/internal/agentruntime.TaskHistoryService';

export async function listTaskHistory(limit = 50, offset = 0): Promise<TaskHistorySummary[]> {
  return await Call.ByName(`${taskHistoryService}.ListTaskHistory`, limit, offset) as TaskHistorySummary[];
}

export async function getTaskHistory(taskId: string): Promise<TaskHistoryRecord> {
  return await Call.ByName(`${taskHistoryService}.GetTaskHistory`, taskId) as TaskHistoryRecord;
}

export async function deleteTaskHistory(taskId: string): Promise<void> {
  await Call.ByName(`${taskHistoryService}.DeleteTaskHistory`, taskId);
}


export type ToolRisk = 'read' | 'write' | 'destructive';
export type ToolDefinition = {
  id: string;
  name: string;
  description: string;
  inputSchema: Record<string, unknown>;
  risk: ToolRisk;
  externalService?: boolean;
  externalData?: boolean;
  requiresApproval?: boolean;
  estimatedCost?: { amount: number; unit: string };
  timeoutMillis: number;
};

export type ToolAuthorizationDecision = {
  status: 'authorized' | 'approval_required' | 'blocked';
  allowed: boolean;
  approvalRequired: boolean;
  blocked: boolean;
  reasons?: string[];
};

const toolAuthorizationService = 'github.com/xBukoPie/Agent-Hub/internal/toolregistry.Service';

export async function listTools(): Promise<ToolDefinition[]> {
  return await Call.ByName(`${toolAuthorizationService}.ListTools`) as ToolDefinition[];
}

export async function getAgentToolPermissions(agentId: string): Promise<string[]> {
  return await Call.ByName(`${toolAuthorizationService}.GetAgentToolPermissions`, agentId) as string[];
}

export async function setAgentToolPermission(agentId: string, toolId: string, allowed: boolean): Promise<void> {
  await Call.ByName(`${toolAuthorizationService}.SetAgentToolPermission`, agentId, toolId, allowed);
}

// Preflight only: this method never invokes the tool handler.
export async function authorizeToolCall(
  agentId: string,
  toolId: string,
  inputJSON: string,
  userApprovalGranted: boolean
): Promise<ToolAuthorizationDecision> {
  return await Call.ByName(
    `${toolAuthorizationService}.AuthorizeToolCall`,
    agentId,
    toolId,
    inputJSON,
    userApprovalGranted
  ) as ToolAuthorizationDecision;
}


export type ToolExecutionResult = {
  executionId?: string;
  status: 'approval_required' | 'blocked' | 'running' | 'completed' | 'failed' | 'cancelled' | 'timed_out' | string;
  approvalToken?: string;
  reasons?: string[];
  output?: unknown;
  error?: string;
  accountingError?: string;
  auditError?: string;
  startedAt?: string;
  completedAt?: string;
  durationMillis?: number;
};

// A token returned by an approval_required result is bound to one agent,
// tool, and exact input payload. It expires and can be consumed only once.
export async function startToolCall(
  agentId: string,
  toolId: string,
  inputJSON: string,
  approvalToken = ''
): Promise<ToolExecutionResult> {
  return await Call.ByName(
    `${toolAuthorizationService}.StartToolCall`,
    agentId,
    toolId,
    inputJSON,
    approvalToken
  ) as ToolExecutionResult;
}

export async function getToolExecution(executionId: string): Promise<ToolExecutionResult> {
  return await Call.ByName(`${toolAuthorizationService}.GetToolExecution`, executionId) as ToolExecutionResult;
}

export async function cancelToolExecution(executionId: string): Promise<boolean> {
  return await Call.ByName(`${toolAuthorizationService}.CancelToolExecution`, executionId) as boolean;
}

export function onToolExecutionUpdated(handler: (result: ToolExecutionResult) => void): () => void {
  try {
    return Events.On('tool:execution:updated', (event) => {
      handler(event.data as ToolExecutionResult);
    });
  } catch {
    // Browser preview does not provide the desktop event bridge.
    return () => {};
  }
}


export type WorkflowStep = {
  id: string;
  title: string;
  agentId: string;
  prompt: string;
};

export type WorkflowDefinition = {
  id: string;
  name: string;
  description?: string;
  steps: WorkflowStep[];
};

const workflowService = 'github.com/xBukoPie/Agent-Hub/internal/workflows.Service';

export async function listWorkflows(): Promise<WorkflowDefinition[]> {
  return await Call.ByName(`${workflowService}.ListWorkflows`) as WorkflowDefinition[];
}

export async function getWorkflow(id: string): Promise<WorkflowDefinition> {
  return await Call.ByName(`${workflowService}.GetWorkflow`, id) as WorkflowDefinition;
}

export async function saveWorkflow(definition: WorkflowDefinition): Promise<WorkflowDefinition> {
  return await Call.ByName(`${workflowService}.SaveWorkflow`, definition) as WorkflowDefinition;
}

export async function deleteWorkflow(id: string): Promise<void> {
  await Call.ByName(`${workflowService}.DeleteWorkflow`, id);
}

export type WorkflowRunStep = {
  stepId: string;
  title: string;
  agentId: string;
  providerId?: string;
  modelId?: string;
  auto?: boolean;
  status: string;
  childTaskId?: string;
  message?: string;
  startedAt?: string;
  finishedAt?: string;
};

export type WorkflowRun = {
  id: string;
  workflowId: string;
  workflowName: string;
  definitionSteps: WorkflowStep[];
  steps: WorkflowRunStep[];
  status: string;
  message?: string;
  currentStepId?: string;
  createdAt: string;
  updatedAt: string;
  startedAt?: string;
  finishedAt?: string;
};

export type WorkflowPendingToolApproval = {
  pending: boolean;
  approval?: {
    toolId: string;
    toolName: string;
    description: string;
    arguments: string;
  };
};
export type WorkflowSchedule = {
  id: string;
  workflowId: string;
  enabled: boolean;
  frequency: 'daily' | 'weekly';
  localTime: string;
  weekdays: number[];
  timeZone: string;
  nextRunAt: string;
  lastRunAt?: string;
  lastRunId?: string;
  lastOutcome?: string;
  lastMessage?: string;
};

export type WorkflowScheduleInput = Omit<WorkflowSchedule, 'nextRunAt' | 'lastRunAt' | 'lastRunId' | 'lastOutcome' | 'lastMessage'>;
export type WorkflowAutomationSettings = { runtimeMode: 'app_open' | 'background' };

const workflowSchedulerService = 'github.com/xBukoPie/Agent-Hub/internal/workflows.SchedulerService';

export async function listWorkflowSchedules(): Promise<WorkflowSchedule[]> {
  return await Call.ByName(`${workflowSchedulerService}.ListWorkflowSchedules`) as WorkflowSchedule[];
}

export async function saveWorkflowSchedule(schedule: WorkflowScheduleInput): Promise<WorkflowSchedule> {
  return await Call.ByName(`${workflowSchedulerService}.SaveWorkflowSchedule`, schedule) as WorkflowSchedule;
}

export async function setWorkflowScheduleEnabled(id: string, enabled: boolean): Promise<WorkflowSchedule> {
  return await Call.ByName(`${workflowSchedulerService}.SetWorkflowScheduleEnabled`, id, enabled) as WorkflowSchedule;
}

export async function deleteWorkflowSchedule(id: string): Promise<void> {
  await Call.ByName(`${workflowSchedulerService}.DeleteWorkflowSchedule`, id);
}

export async function getWorkflowAutomationSettings(): Promise<WorkflowAutomationSettings> {
  return await Call.ByName(`${workflowSchedulerService}.GetWorkflowAutomationSettings`) as WorkflowAutomationSettings;
}

export async function updateWorkflowAutomationSettings(settings: WorkflowAutomationSettings): Promise<WorkflowAutomationSettings> {
  return await Call.ByName(`${workflowSchedulerService}.UpdateWorkflowAutomationSettings`, settings) as WorkflowAutomationSettings;
}


const workflowExecutionService = 'github.com/xBukoPie/Agent-Hub/internal/workflows.ExecutionService';

export async function startWorkflowRun(workflowId: string): Promise<WorkflowRun> {
  return await Call.ByName(`${workflowExecutionService}.StartWorkflowRun`, workflowId) as WorkflowRun;
}

export async function continueWorkflowRun(runId: string, approveProvider: boolean): Promise<WorkflowRun> {
  return await Call.ByName(`${workflowExecutionService}.ContinueWorkflowRun`, runId, approveProvider) as WorkflowRun;
}

export async function cancelWorkflowRun(runId: string): Promise<WorkflowRun> {
  return await Call.ByName(`${workflowExecutionService}.CancelWorkflowRun`, runId) as WorkflowRun;
}

export async function getWorkflowRun(runId: string): Promise<WorkflowRun> {
  return await Call.ByName(`${workflowExecutionService}.GetWorkflowRun`, runId) as WorkflowRun;
}

export async function listWorkflowRuns(limit = 30): Promise<WorkflowRun[]> {
  return await Call.ByName(`${workflowExecutionService}.ListWorkflowRuns`, limit) as WorkflowRun[];
}

export async function deleteWorkflowRun(runId: string): Promise<void> {
  await Call.ByName(`${workflowExecutionService}.DeleteWorkflowRun`, runId);
}

export async function getWorkflowPendingToolApproval(runId: string): Promise<WorkflowPendingToolApproval> {
  return await Call.ByName(`${workflowExecutionService}.GetWorkflowPendingToolApproval`, runId) as WorkflowPendingToolApproval;
}

export async function approveWorkflowTool(runId: string): Promise<WorkflowRun> {
  return await Call.ByName(`${workflowExecutionService}.ApproveWorkflowTool`, runId) as WorkflowRun;
}

export async function rejectWorkflowTool(runId: string): Promise<WorkflowRun> {
  return await Call.ByName(`${workflowExecutionService}.RejectWorkflowTool`, runId) as WorkflowRun;
}


export type SwarmTask = {
  id: string;
  title: string;
  agentId: string;
  prompt: string;
  dependsOn: string[];
  contextFrom?: string[];
};

export type SwarmDefinition = {
  id: string;
  name: string;
  description?: string;
  memberIds: string[];
  tasks: SwarmTask[];
};

export type SwarmPlan = {
  name: string;
  description?: string;
  tasks: SwarmTask[];
};

export type SwarmPlanResult = {
  status: string;
  message: string;
  plan?: SwarmPlan;
  providerId?: string;
  modelId?: string;
};

export type SwarmRunNode = {
  taskId: string;
  status: string;
  childTaskId?: string;
  message?: string;
  startedAt?: string;
  finishedAt?: string;
};

export type SwarmRun = {
  id: string;
  definitionId: string;
  definitionName: string;
  definition: SwarmDefinition;
  status: string;
  currentNodeId?: string;
  message?: string;
  nodes: SwarmRunNode[];
  createdAt: string;
  updatedAt: string;
  startedAt: string;
  finishedAt?: string;
};

export type SwarmRunRetentionSettings = {
  enabled: boolean;
  keepRecent: number;
};

export type SwarmRunHistoryInfo = {
  storedRuns: number;
  limit: number;
  warningThreshold: number;
  criticalThreshold: number;
  warningLevel: '' | 'warning' | 'critical';
  retention: SwarmRunRetentionSettings;
};

export type PendingToolApproval = {
  toolId: string;
  toolName: string;
  description: string;
  arguments: string;
};

const swarmService = 'github.com/xBukoPie/Agent-Hub/internal/swarm.Service';

export async function generateSwarmPlan(
  goal: string,
  memberIds: string[],
  coordinatorAgentId: string,
  consent = false
): Promise<SwarmPlanResult> {
  return await Call.ByName(
    `${swarmService}.GenerateSwarmPlan`,
    goal,
    memberIds,
    coordinatorAgentId,
    consent
  ) as SwarmPlanResult;
}

export async function listSwarmDefinitions(): Promise<SwarmDefinition[]> {
  return await Call.ByName(`${swarmService}.ListSwarmDefinitions`) as SwarmDefinition[];
}

export async function getSwarmDefinition(id: string): Promise<SwarmDefinition> {
  return await Call.ByName(`${swarmService}.GetSwarmDefinition`, id) as SwarmDefinition;
}

export async function saveSwarmDefinition(definition: SwarmDefinition): Promise<SwarmDefinition> {
  return await Call.ByName(`${swarmService}.SaveSwarmDefinition`, definition) as SwarmDefinition;
}

export async function deleteSwarmDefinition(id: string): Promise<void> {
  await Call.ByName(`${swarmService}.DeleteSwarmDefinition`, id);
}

export async function startSwarmRun(definitionId: string): Promise<SwarmRun> {
  return await Call.ByName(`${swarmService}.StartSwarmRun`, definitionId) as SwarmRun;
}

export async function continueSwarmRun(runId: string, approveProvider: boolean): Promise<SwarmRun> {
  return await Call.ByName(`${swarmService}.ContinueSwarmRun`, runId, approveProvider) as SwarmRun;
}

export async function cancelSwarmRun(runId: string): Promise<SwarmRun> {
  return await Call.ByName(`${swarmService}.CancelSwarmRun`, runId) as SwarmRun;
}

export async function getSwarmRun(runId: string): Promise<SwarmRun> {
  return await Call.ByName(`${swarmService}.GetSwarmRun`, runId) as SwarmRun;
}

export async function listSwarmRuns(limit = 50): Promise<SwarmRun[]> {
  return await Call.ByName(`${swarmService}.ListSwarmRuns`, limit) as SwarmRun[];
}

export async function deleteSwarmRun(runId: string): Promise<void> {
  await Call.ByName(`${swarmService}.DeleteSwarmRun`, runId);
}

export async function updateRunRetentionSettings(settings: SwarmRunRetentionSettings): Promise<SwarmRunRetentionSettings> {
  return await Call.ByName(`${swarmService}.UpdateRunRetentionSettings`, settings) as SwarmRunRetentionSettings;
}

export async function getRunHistoryInfo(): Promise<SwarmRunHistoryInfo> {
  return await Call.ByName(`${swarmService}.GetRunHistoryInfo`) as SwarmRunHistoryInfo;
}

export async function getSwarmPendingToolApproval(runId: string): Promise<{ pending: boolean; approval?: PendingToolApproval }> {
  return await Call.ByName(`${swarmService}.GetSwarmPendingToolApproval`, runId) as { pending: boolean; approval?: PendingToolApproval };
}


export type Project = {
  id: string;
  name: string;
  description: string;
  createdAt: string;
  updatedAt: string;
  archivedAt?: string;
};

export type ProjectAssociations = {
  conversationIds: string[];
  mediaAssetIds: string[];
};

export type ProjectExecutionAssociations = {
  agentTaskIds: string[];
  swarmRunIds: string[];
};

const projectService = 'github.com/xBukoPie/Agent-Hub/internal/projectservice.Service';

export async function listProjects(includeArchived = false): Promise<Project[]> {
  return await Call.ByName(`${projectService}.ListProjects`, includeArchived) as Project[];
}

export async function getProject(id: string): Promise<Project> {
  return await Call.ByName(`${projectService}.GetProject`, id) as Project;
}

export async function createProject(name: string, description: string): Promise<Project> {
  return await Call.ByName(`${projectService}.CreateProject`, name, description) as Project;
}

export async function updateProject(id: string, name: string, description: string): Promise<Project> {
  return await Call.ByName(`${projectService}.UpdateProject`, id, name, description) as Project;
}

export async function archiveProject(id: string): Promise<Project> {
  return await Call.ByName(`${projectService}.ArchiveProject`, id) as Project;
}

export async function restoreProject(id: string): Promise<Project> {
  return await Call.ByName(`${projectService}.RestoreProject`, id) as Project;
}

export async function deleteProject(id: string): Promise<void> {
  await Call.ByName(`${projectService}.DeleteProject`, id);
}

export async function getProjectAssociations(projectId: string): Promise<ProjectAssociations> {
  return await Call.ByName(`${projectService}.GetProjectAssociations`, projectId) as ProjectAssociations;
}

export async function getProjectExecutionAssociations(projectId: string): Promise<ProjectExecutionAssociations> {
  return await Call.ByName(`${projectService}.GetProjectExecutionAssociations`, projectId) as ProjectExecutionAssociations;
}

export async function addAgentTaskToProject(projectId: string, taskId: string): Promise<void> {
  await Call.ByName(`${projectService}.AddAgentTaskToProject`, projectId, taskId);
}

export async function removeAgentTaskFromProject(projectId: string, taskId: string): Promise<void> {
  await Call.ByName(`${projectService}.RemoveAgentTaskFromProject`, projectId, taskId);
}

export async function addSwarmRunToProject(projectId: string, runId: string): Promise<void> {
  await Call.ByName(`${projectService}.AddSwarmRunToProject`, projectId, runId);
}

export async function removeSwarmRunFromProject(projectId: string, runId: string): Promise<void> {
  await Call.ByName(`${projectService}.RemoveSwarmRunFromProject`, projectId, runId);
}

export async function addConversationToProject(projectId: string, conversationId: string): Promise<void> {
  await Call.ByName(`${projectService}.AddConversationToProject`, projectId, conversationId);
}

export async function removeConversationFromProject(projectId: string, conversationId: string): Promise<void> {
  await Call.ByName(`${projectService}.RemoveConversationFromProject`, projectId, conversationId);
}

export async function setConversationProjectContext(projectId: string, conversationId: string): Promise<void> {
  await Call.ByName(`${projectService}.SetConversationProjectContext`, projectId, conversationId);
}

export async function getConversationProjectContext(conversationId: string): Promise<string> {
  return await Call.ByName(`${projectService}.GetConversationProjectContext`, conversationId) as string;
}

export async function addMediaAssetToProject(projectId: string, assetId: string): Promise<void> {
  await Call.ByName(`${projectService}.AddMediaAssetToProject`, projectId, assetId);
}

export async function removeMediaAssetFromProject(projectId: string, assetId: string): Promise<void> {
  await Call.ByName(`${projectService}.RemoveMediaAssetFromProject`, projectId, assetId);
}


export type Vault = {
  id: string;
  name: string;
  rootPath: string;
  status: 'available' | 'missing' | 'inaccessible' | 'needs_revalidation';
  createdAt: string;
  lastVerifiedAt?: string;
};

export type ProjectVaultAssociation = {
  projectId: string;
  vaultId: string;
  scopes: string[];
  createdAt: string;
  updatedAt: string;
};

export type VaultTreeEntry = {
  name: string;
  relativePath: string;
  kind: 'directory' | 'markdown';
  size: number;
  modifiedAt: string;
};

export type MarkdownFile = {
  relativePath: string;
  size: number;
  modifiedAt: string;
};

export type KnowledgeIndexStatus = {
  indexedFiles: number;
  indexedBytes: number;
  lastRefreshedAt?: string;
  lastAdded: number;
  lastUpdated: number;
  lastUnchanged: number;
  lastRemoved: number;
  schemaVersion: number;
};

export type KnowledgeIndexResult = {
  indexedFiles: number;
  indexedBytes: number;
  added: number;
  updated: number;
  unchanged: number;
  removed: number;
  refreshedAt: string;
};

export type KnowledgeSearchResult = {
  projectId: string;
  vaultId: string;
  vaultName: string;
  relativePath: string;
  heading: string;
  startLine: number;
  endLine: number;
  excerpt: string;
};

export type KnowledgeSearchResponse = {
  query: string;
  results: KnowledgeSearchResult[];
  staleEntries: number;
  searchedAt: string;
};

const vaultService = 'github.com/xBukoPie/Agent-Hub/internal/vaultservice.Service';
const knowledgeService = 'github.com/xBukoPie/Agent-Hub/internal/knowledge.Service';

export async function selectVaultDirectory(): Promise<string> {
  return await Call.ByName(`${vaultService}.SelectVaultDirectory`) as string;
}

export async function listVaults(): Promise<Vault[]> {
  return await Call.ByName(`${vaultService}.ListVaults`) as Vault[];
}

export async function registerVault(name: string, rootPath: string): Promise<Vault> {
  return await Call.ByName(`${vaultService}.RegisterVault`, name, rootPath) as Vault;
}

export async function verifyVault(id: string): Promise<Vault> {
  return await Call.ByName(`${vaultService}.VerifyVault`, id) as Vault;
}

export async function unregisterVault(id: string): Promise<void> {
  await Call.ByName(`${vaultService}.UnregisterVault`, id);
}

export async function getProjectVaultAssociations(projectId: string): Promise<ProjectVaultAssociation[]> {
  return await Call.ByName(`${knowledgeService}.GetProjectVaultAssociations`, projectId) as ProjectVaultAssociation[];
}

export async function associateVaultWithProject(projectId: string, vaultId: string): Promise<ProjectVaultAssociation> {
  return await Call.ByName(`${knowledgeService}.AssociateVaultWithProject`, projectId, vaultId) as ProjectVaultAssociation;
}

export async function setProjectVaultScopes(projectId: string, vaultId: string, scopes: string[]): Promise<ProjectVaultAssociation> {
  return await Call.ByName(`${knowledgeService}.SetProjectVaultScopes`, projectId, vaultId, scopes) as ProjectVaultAssociation;
}

export async function removeVaultFromProject(projectId: string, vaultId: string): Promise<void> {
  await Call.ByName(`${knowledgeService}.RemoveVaultFromProject`, projectId, vaultId);
}

export async function listVaultTree(vaultId: string, relativeDir = '.'): Promise<VaultTreeEntry[]> {
  return await Call.ByName(`${knowledgeService}.ListVaultTree`, vaultId, relativeDir) as VaultTreeEntry[];
}

export async function listProjectMarkdown(projectId: string, vaultId: string): Promise<MarkdownFile[]> {
  return await Call.ByName(`${knowledgeService}.ListProjectMarkdown`, projectId, vaultId) as MarkdownFile[];
}

export async function readProjectMarkdown(projectId: string, vaultId: string, relativePath: string): Promise<string> {
  return await Call.ByName(`${knowledgeService}.ReadProjectMarkdown`, projectId, vaultId, relativePath) as string;
}

export async function indexProjectVault(projectId: string, vaultId: string): Promise<KnowledgeIndexResult> {
  return await Call.ByName(`${knowledgeService}.IndexProjectVault`, projectId, vaultId) as KnowledgeIndexResult;
}

export async function getProjectVaultIndexStatus(projectId: string, vaultId: string): Promise<KnowledgeIndexStatus> {
  return await Call.ByName(`${knowledgeService}.GetProjectVaultIndexStatus`, projectId, vaultId) as KnowledgeIndexStatus;
}

export async function searchProjectKnowledge(projectId: string, query: string, limit = 8): Promise<KnowledgeSearchResponse> {
  return await Call.ByName(`${knowledgeService}.SearchProjectKnowledge`, projectId, query, limit) as KnowledgeSearchResponse;
}


export type MCPServerConfig = {
  id: string;
  name: string;
  command: string;
  args: string[];
  workingDirectory?: string;
  enabled: boolean;
  createdAt?: string;
  updatedAt?: string;
};

export type MCPToolInfo = {
  id: string;
  name: string;
  title?: string;
  description?: string;
  inputSchema: Record<string, unknown>;
  registered: boolean;
  registrationError?: string;
  readOnlyHint?: boolean;
  destructiveHint?: boolean;
};

export type MCPResourceInfo = {
  uri: string;
  name: string;
  title?: string;
  description?: string;
  mimeType?: string;
  size?: number;
};

export type MCPPromptArgument = {
  name: string;
  title?: string;
  description?: string;
  required?: boolean;
};

export type MCPPromptInfo = {
  name: string;
  title?: string;
  description?: string;
  arguments?: MCPPromptArgument[];
};

export type MCPServerView = {
  config: MCPServerConfig;
  status: 'configured' | 'connecting' | 'connected' | 'disconnecting' | 'disconnected' | 'error' | string;
  serverName?: string;
  serverVersion?: string;
  protocolVersion?: string;
  lastConnectedAt?: string;
  lastError?: string;
  tools: MCPToolInfo[];
  resources: MCPResourceInfo[];
  prompts: MCPPromptInfo[];
};

const integrationService = 'github.com/xBukoPie/Agent-Hub/internal/integrations.Service';

export async function listMCPServers(): Promise<MCPServerView[]> {
  return await Call.ByName(`${integrationService}.ListMCPServers`) as MCPServerView[];
}

export async function saveMCPServer(config: MCPServerConfig): Promise<MCPServerView> {
  return await Call.ByName(`${integrationService}.SaveMCPServer`, config) as MCPServerView;
}

export async function removeMCPServer(id: string): Promise<void> {
  await Call.ByName(`${integrationService}.RemoveMCPServer`, id);
}

export async function connectMCPServer(id: string): Promise<MCPServerView> {
  return await Call.ByName(`${integrationService}.ConnectMCPServer`, id) as MCPServerView;
}

export async function disconnectMCPServer(id: string): Promise<void> {
  await Call.ByName(`${integrationService}.DisconnectMCPServer`, id);
}

export async function refreshMCPServer(id: string): Promise<MCPServerView> {
  return await Call.ByName(`${integrationService}.RefreshMCPServer`, id) as MCPServerView;
}

export type MCPResourcePreview = {
  uri: string;
  mimeType?: string;
  text: string;
  trustNotice: string;
};

export type MCPPromptPreview = {
  name: string;
  description?: string;
  content: unknown;
  trustNotice: string;
};

export async function readMCPResource(serverId: string, uri: string): Promise<MCPResourcePreview> {
  return await Call.ByName(`${integrationService}.ReadMCPResource`, serverId, uri) as MCPResourcePreview;
}

export async function getMCPServerPrompt(serverId: string, name: string, argumentsMap: Record<string, string>): Promise<MCPPromptPreview> {
  return await Call.ByName(`${integrationService}.GetMCPServerPrompt`, serverId, name, argumentsMap) as MCPPromptPreview;
}

export type CLIAgentInfo = {
  id: string;
  name: string;
  executable: string;
  path?: string;
  detected: boolean;
  status: 'not_found' | 'detected_not_executed' | string;
};

export async function discoverCLIAgents(): Promise<CLIAgentInfo[]> {
  return await Call.ByName(`${integrationService}.DiscoverCLIAgents`) as CLIAgentInfo[];
}

export type UpdateStatus = {
  currentVersion: string;
  channel: 'stable' | 'testing';
  state: 'idle' | 'checking' | 'up-to-date' | 'update-available' | 'downloading' | 'handing-off' | 'error';
  message: string;
  latestVersion?: string;
  releaseNotes?: string;
  publishedAt?: string;
  packageSize?: number;
  canInstall: boolean;
};

const updaterService = 'github.com/xBukoPie/Agent-Hub/internal/updater.Service';

export async function getUpdateStatus(): Promise<UpdateStatus> {
  return await Call.ByName(`${updaterService}.GetStatus`) as UpdateStatus;
}

export async function checkForUpdates(): Promise<UpdateStatus> {
  return await Call.ByName(`${updaterService}.CheckForUpdates`) as UpdateStatus;
}

export async function downloadAndInstallUpdate(): Promise<UpdateStatus> {
  return await Call.ByName(`${updaterService}.DownloadAndInstallUpdate`) as UpdateStatus;
}

export async function confirmUpdateStartup(): Promise<void> {
  await Call.ByName(`${updaterService}.ConfirmStartup`);
}
