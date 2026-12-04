// What a screen reader hears for /skills picker entries and chips. The
// picker's detail pane is visual only, so an option's name carries what it
// shows: an MCP tool's server and required parameters, and why an entry can't
// be chosen.
import type { SkillDescriptor } from "../services/api";

function spokenName(skill: SkillDescriptor): string {
  return skill.mcp_server ? `${skill.mcp_tool}, tool from ${skill.mcp_server}` : skill.name;
}

/** unavailableHint is the translated reason an unavailable entry can't be chosen. */
export function skillOptionLabel(skill: SkillDescriptor, unavailableHint: string): string {
  if (skill.unavailable) return `${spokenName(skill)}, ${unavailableHint} ${skill.description}`;
  const required = skill.mcp_server ? (skill.parameters?.required ?? []) : [];
  const needs = required.length ? `. Required: ${required.join(", ")}.` : "";
  return `${spokenName(skill)}: ${skill.description}${needs}`;
}

function chipName(skill: SkillDescriptor): string {
  return skill.mcp_server
    ? `Tool ${skill.mcp_tool} from ${skill.mcp_server}`
    : `Skill ${skill.name}`;
}

export function skillAttachedText(skill: SkillDescriptor): string {
  return `${chipName(skill)} attached.`;
}

export function skillRemovedText(skill: SkillDescriptor): string {
  return `${chipName(skill)} removed.`;
}
