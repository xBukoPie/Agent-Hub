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
