// What a "modelchange" marker says, for the transcript and for VoiceOver. A
// settings change names what changed (profile, model, reasoning, tools,
// compaction nudge, system prompt); an informational marker (bare /model,
// errors) has none of those and only its text.
import type { Message } from "../types";
import { prettyModelName } from "./modelNames";

export interface ModelChangeData {
  from?: string;
  to?: string;
  from_display?: string;
  to_display?: string;
  reasoning_to?: string;
  profile_to?: string;
  tools_on?: string[];
  tools_off?: string[];
  compact_nudge_tokens?: number;
  /** Set when the keep-warm window changed; 0 means turned off. */
  cache_keep_warm_minutes?: number;
  system_prompt_changed?: boolean;
  /** Set on a "profileturn" marker: a +Profile message's one turn starts
   *  ("running as") or ends ("back to"). Not a settings change. */
  profile_mention_phase?: "start" | "end";
  text?: string;
  /** Set on a warning when the provider served another model than the one requested. */
  routing?: RoutingNotice;
}

/** A provider routing notice (loop.RoutingNotice). */
export interface RoutingNotice {
  title: string;
  from: string;
  to: string;
  detail: string;
  recovered: boolean;
}

/** What VoiceOver hears when a routing notice arrives. */
export function routingNoticeAnnouncement(n: RoutingNotice): string {
  return `Model change notice. ${n.title}: ${n.from} to ${n.to}.`;
}

export function modelChangeData(message: Pick<Message, "user_data">): ModelChangeData {
  if (!message.user_data) return {};
  try {
    return typeof message.user_data === "string"
      ? JSON.parse(message.user_data)
      : (message.user_data as ModelChangeData);
  } catch {
    return {};
  }
}

// The server's display name is the id unless the model was given a name;
// prettify ids the way the model picker does.
export function modelChangeName(id = "", display = ""): string {
  return display && display !== id ? display : prettyModelName(id);
}

/** Whether the marker records a settings change, rather than only text. */
export function isSettingsChange(d: ModelChangeData): boolean {
  return (
    !!d.to ||
    !!d.reasoning_to ||
    !!d.profile_to ||
    !!d.tools_on?.length ||
    !!d.tools_off?.length ||
    !!d.compact_nudge_tokens ||
    d.cache_keep_warm_minutes !== undefined ||
    !!d.system_prompt_changed
  );
}

/** One sentence for a settings change, since its chips ("+", "−", arrows)
 *  read poorly one by one; "" for an informational marker. */
export function modelChangeAnnouncement(d: ModelChangeData): string {
  if (d.profile_mention_phase && d.profile_to) {
    return `${d.profile_mention_phase === "start" ? "Running as" : "Back to"} ${d.profile_to}.`;
  }
  if (!isSettingsChange(d)) return "";
  const parts: string[] = [];
  if (d.profile_to) parts.push(`profile changed to ${d.profile_to}`);
  if (d.to) {
    const from = modelChangeName(d.from, d.from_display) || "previous model";
    parts.push(`model changed from ${from} to ${modelChangeName(d.to, d.to_display)}`);
  }
  if (d.reasoning_to) parts.push(`reasoning changed to ${d.reasoning_to}`);
  if (d.tools_on?.length) parts.push(`tools turned on: ${d.tools_on.join(", ")}`);
  if (d.tools_off?.length) parts.push(`tools turned off: ${d.tools_off.join(", ")}`);
  if (d.compact_nudge_tokens) {
    parts.push(`compaction nudge set to ${d.compact_nudge_tokens / 1000}k tokens`);
  }
  if (d.cache_keep_warm_minutes !== undefined) {
    parts.push(
      d.cache_keep_warm_minutes
        ? `cache kept warm for ${d.cache_keep_warm_minutes} minutes`
        : "cache warming turned off",
    );
  }
  if (d.system_prompt_changed) parts.push("system prompt changed");
  const sentence = parts.join("; ");
  return `${sentence.charAt(0).toUpperCase()}${sentence.slice(1)}.`;
}
