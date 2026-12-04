// Targets for the Ctrl+M jump keys: the last reply (R), the last error (E) and
// the last tool result (T). Picked from the conversation's items, never from
// the DOM, so a target whose chunk is not mounted yet is still found.
import type { ConversationViewMode } from "../services/settings";
import type { CoalescedItem } from "../vue/components/coalesce";
import {
  isDeliveredUserMessage,
  isVisibleConversationMessage,
  messageUserInput,
} from "./conversationView";
import { llmData } from "./llmData";
import { toolHeadline } from "./toolMeta";

export type JumpKind = "reply" | "error" | "tool";

/** The item to jump to, and whether the current view hides it. */
export interface JumpTarget {
  item: CoalescedItem;
  hidden: boolean;
}

function agentText(item: CoalescedItem): string {
  if (item.type !== "message" || item.message?.type !== "agent") return "";
  const content = llmData(item.message)?.Content ?? [];
  return content
    .filter((c) => c.Type === 2)
    .map((c) => c.Text ?? "")
    .join("")
    .trim();
}

// As the error row shows it (Message.vue).
function errorText(item: CoalescedItem): string {
  const content = item.message ? (llmData(item.message)?.Content ?? []) : [];
  return content.find((c) => c.Type === 2)?.Text?.trim() || "An error occurred";
}

function isTarget(item: CoalescedItem, kind: JumpKind, mode: ConversationViewMode): boolean {
  if (item.carried) return false;
  switch (kind) {
    case "reply":
      if (mode === "brief") return isDeliveredUserMessage(item);
      return agentText(item) !== "";
    case "error":
      return item.type === "tool"
        ? !!item.hasResult && !!item.toolError
        : item.message?.type === "error";
    case "tool":
      return item.type === "tool" && !!item.hasResult;
  }
}

function isShown(item: CoalescedItem, mode: ConversationViewMode): boolean {
  if (mode === "all") return true;
  if (item.type === "tool") return mode === "brief" && isDeliveredUserMessage(item);
  return !!item.message && isVisibleConversationMessage(item.message, mode);
}

/** The newest item of this kind. A reply is the newest one the view shows; an
 *  error or tool result may be hidden by the view, which the caller says. */
export function findJumpTarget(
  items: readonly CoalescedItem[],
  kind: JumpKind,
  mode: ConversationViewMode,
): JumpTarget | null {
  for (let i = items.length - 1; i >= 0; i--) {
    const item = items[i];
    if (!isTarget(item, kind, mode)) continue;
    const hidden = !isShown(item, mode);
    if (kind === "reply" && hidden) continue;
    return { item, hidden };
  }
  return null;
}

function firstLine(text: string): string {
  return text.split(/\r?\n/, 1)[0].trim();
}

function toolLabel(item: CoalescedItem): string {
  const name = item.toolName || "tool";
  const headline = toolHeadline(name, item.toolInput);
  return headline && headline !== name ? `${name} ${headline}` : name;
}

/** What VoiceOver hears for a jump: what was reached, or why nothing was. */
export function jumpAnnouncement(kind: JumpKind, target: JumpTarget | null, mac = false): string {
  if (!target) {
    const what = { reply: "replies", error: "errors", tool: "tool results" }[kind];
    return `No ${what} in this conversation.`;
  }
  const { item, hidden } = target;
  const brevity = `Brevity, ${mac ? "Command" : "Control"}+Shift+Y`;
  if (hidden) {
    return kind === "error"
      ? `The last error is a tool result, hidden in this view. ${brevity}, shows it.`
      : `Tool results are hidden in this view. ${brevity}, shows them.`;
  }
  if (kind === "reply") {
    const text =
      item.type === "tool" ? (messageUserInput(item.toolInput).text ?? "") : agentText(item);
    return `Last reply: ${firstLine(text)}`;
  }
  if (item.type === "tool") {
    const status = item.toolError ? "failed" : "done";
    return `${kind === "error" ? "Last error" : "Last tool result"}: ${toolLabel(item)}, ${status}.`;
  }
  return `Last error: ${firstLine(errorText(item))}`;
}
