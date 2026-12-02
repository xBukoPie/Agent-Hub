import { Call } from '@wailsio/runtime';

export type Appearance = {
  compactMode: boolean;
  showHints: boolean;
  reduceMotion: boolean;
};

export type Health = {
  status: string;
  timestamp: string;
};

const service = 'github.com/xBukoPie/Agent-Hub/internal/appservice.Service';

export async function getHealth(): Promise<Health> {
  return await Call.ByName(`${service}.GetHealth`) as Health;
}

export async function getAppearance(): Promise<Appearance> {
  return await Call.ByName(`${service}.GetAppearance`) as Appearance;
}

export async function updateAppearance(appearance: Appearance): Promise<Appearance> {
  return await Call.ByName(`${service}.UpdateAppearance`, appearance) as Appearance;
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

const providerService = 'github.com/xBukoPie/Agent-Hub/internal/providerservice.Service';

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

export async function testProviderModel(providerId: string, modelId: string, consent: boolean): Promise<ModelTestResult> {
  return await Call.ByName(`${providerService}.TestProviderModel`, providerId, modelId, consent) as ModelTestResult;
}
