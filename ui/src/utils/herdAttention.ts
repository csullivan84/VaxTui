/** Words for herd members that need attention (exits, prompts, linked conversations). */

import type { HerdAttentionItem } from "../generated-types";

export function herdAttentionAnnouncement(item: HerdAttentionItem): {
  text: string;
  politeness: "polite" | "assertive";
} {
  const who = `Herd ${item.herd_name}: ${item.label}`;
  switch (item.kind) {
    case "exited": {
      const code = typeof item.exit_code === "number" ? `, code ${item.exit_code}` : "";
      return { text: `${who} exited${code}`, politeness: item.exit_code ? "assertive" : "polite" };
    }
    case "waiting":
      return { text: `${who} is waiting for input`, politeness: "polite" };
    default:
      return { text: `${who} needs you`, politeness: "polite" };
  }
}

const PROCESS_WORDS: Record<string, string> = {
  running: "running",
  closed: "closed",
  missing: "not running",
};
const ATTENTION_WORDS: Record<string, string> = {
  needs_user: "needs you",
  working: "working",
  quiet: "quiet",
};

export interface HerdMemberState {
  process_state: string;
  attention_state: string;
  attention_mark?: string;
  exit_code?: number | null;
}

/** "running, waiting for input", "exited, code 1", "closed, needs you". */
export function herdMemberStateText(m: HerdMemberState): string {
  const parts: string[] = [];
  if (m.attention_mark === "exited") {
    parts.push(typeof m.exit_code === "number" ? `exited, code ${m.exit_code}` : "exited");
  } else {
    parts.push(PROCESS_WORDS[m.process_state] ?? m.process_state);
  }
  if (m.attention_mark === "waiting") parts.push("waiting for input");
  const attention = ATTENTION_WORDS[m.attention_state];
  if (attention) parts.push(attention);
  return parts.join(", ");
}

/** The drawer link's name carries the count, so VoiceOver hears it on the link. */
export function herdsLinkLabel(count: number): string {
  if (!count) return "Herds";
  return `Herds, ${count} ${count === 1 ? "needs" : "need"} attention`;
}

const CONVERSATION_WORDS: Record<string, string> = {
  needs_user: "waiting for you",
  working: "working",
  quiet: "quiet",
};

/** A linked conversation's state in a sentence: "Its linked conversation is waiting for you". */
export function conversationStateWords(state: string): string {
  return CONVERSATION_WORDS[state] ?? "in an unknown state";
}
