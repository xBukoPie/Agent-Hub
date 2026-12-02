import { Call } from '@wailsio/runtime';
import type { SkillScope } from './backend';

export type SkillResource = {
  path: string;
  size: number;
  mediaType: string;
  isText: boolean;
};

export type SkillResourceContent = {
  path: string;
  content: string;
  encoding: 'utf-8' | 'base64';
  mediaType: string;
  checksum: string;
};

const skillService = 'github.com/xBukoPie/Agent-Hub/internal/skillservice.Service';

// Listing returns metadata only. It does not load resource contents.
export async function listSkillResources(
  agentId: string,
  scope: SkillScope,
  skillName: string
): Promise<SkillResource[]> {
  return await Call.ByName(
    `${skillService}.ListSkillResources`,
    agentId,
    scope,
    skillName
  ) as SkillResource[];
}

// Reads exactly one reviewed resource. Binary data is base64 encoded.
export async function readSkillResource(
  agentId: string,
  scope: SkillScope,
  skillName: string,
  relativePath: string
): Promise<SkillResourceContent> {
  return await Call.ByName(
    `${skillService}.ReadSkillResource`,
    agentId,
    scope,
    skillName,
    relativePath
  ) as SkillResourceContent;
}
