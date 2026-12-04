import type { ConversationWithState } from "../types";
import { runningSubagents } from "./runningSubagents";

// Delegated work a conversation is waiting on: background tasks (its own and
// its subagents') and subagents still working or waiting on their tasks.
export interface RunningWorkCounts {
  tasks: number;
  subagents: number;
}

export function runningWorkCounts(
  conversations: ConversationWithState[],
  conversationId: string,
): RunningWorkCounts {
  const own =
    conversations.find((c) => c.conversation_id === conversationId)?.running_background_jobs ?? 0;
  const subagents = runningSubagents(conversations, conversationId);
  return {
    tasks: own + subagents.reduce((sum, sub) => sum + sub.running_background_jobs, 0),
    subagents: subagents.length,
  };
}

function plural(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? "" : "s"}`;
}

// "2 tasks and 1 subagent"; empty when nothing runs.
export function runningWorkPhrase({ tasks, subagents }: RunningWorkCounts): string {
  const parts = [];
  if (tasks) parts.push(plural(tasks, "task"));
  if (subagents) parts.push(plural(subagents, "subagent"));
  return parts.join(" and ");
}
