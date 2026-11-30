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

const service = 'appservice.Service';

export async function getHealth(): Promise<Health> {
  return await Call.ByName(`${service}.GetHealth`) as Health;
}

export async function getAppearance(): Promise<Appearance> {
  return await Call.ByName(`${service}.GetAppearance`) as Appearance;
}

export async function updateAppearance(appearance: Appearance): Promise<Appearance> {
  return await Call.ByName(`${service}.UpdateAppearance`, appearance) as Appearance;
}

const credentialService = 'credentialservice.Service';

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
