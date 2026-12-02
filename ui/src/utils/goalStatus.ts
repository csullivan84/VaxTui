// A conversation's /goal (see server/goal.go and db.Goal): the status line the
// status bar shows and what VoiceOver hears when the goal changes.

export interface Goal {
  objective: string;
  verify?: string;
  status: "active" | "checking" | "paused" | "done" | "off";
  reason?: string;
  turns: number;
  limit: number;
  generation: number;
}

// The goal stored in a conversation's options, or null.
export function conversationGoal(
  conversation: { conversation_options?: string } | null | undefined,
): Goal | null {
  if (!conversation?.conversation_options) return null;
  try {
    const goal = JSON.parse(conversation.conversation_options)?.goal;
    return goal?.objective ? (goal as Goal) : null;
  } catch {
    return null;
  }
}

// The status bar's goal line; null once the goal is stopped. Same words as
// the server's reply to a bare /goal (goalStatusLabel).
export function goalStatusLine(goal: Goal | null): string | null {
  if (!goal || goal.status === "off") return null;
  return `Goal: ${goal.objective}. ${goalStatusLabel(goal)}`;
}

function goalStatusLabel(goal: Goal): string {
  switch (goal.status) {
    case "active":
      return `Active, turn ${goal.turns + 1} of ${goal.limit}.`;
    case "checking":
      return "Checking the work.";
    case "paused":
      return `Paused: ${goal.reason}. Send /goal resume to continue.`;
    case "done":
      return "Done: the reviewer accepted it.";
  }
  return "Stopped.";
}

// What to announce when a conversation's goal changes from prev to next: an
// acceptance, a rejection or a pause. Turn counts are not announced, and
// neither is a goal first seen (prev null), as when a conversation loads.
export function goalAnnouncement(prev: Goal | null, next: Goal | null): string | null {
  if (!prev || !next || prev.status === next.status) return null;
  const sameGoal = prev.generation === next.generation;
  if (next.status === "done") return "Goal accepted: the reviewer confirmed it is met.";
  if (next.status === "paused") return `Goal paused: ${next.reason}.`;
  if (sameGoal && prev.status === "checking" && next.status === "active") {
    return "Goal not accepted yet. The agent keeps working.";
  }
  return null;
}
