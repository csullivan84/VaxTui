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
  // What an active goal is waiting for, such as "background job: npm run dev".
  waiting?: string;
  // With a wait limit (minutes), the work the goal last stopped waiting on.
  wait_limit_minutes?: number;
  wait_expired?: string;
  // The background model a check runs on, when it is not the conversation's.
  reviewer_model?: string;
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
      return `Active, turn ${goal.turns + 1} of ${goal.limit}${
        goal.waiting ? `, waiting on ${goal.waiting}` : ""
      }.`;
    case "checking":
      return goal.reviewer_model
        ? `Checking the work on ${goal.reviewer_model}.`
        : "Checking the work.";
    case "paused":
      return `Paused: ${goal.reason}. Send /goal resume to continue.`;
    case "done":
      return "Done: the reviewer accepted it.";
  }
  return "Stopped.";
}

// What to announce when a conversation's goal changes from prev to next: a
// stop, a check, an acceptance, a rejection, a pause, a resume, a new wait or
// a wait given up at the wait limit.
// Turn counts are not announced, and neither is a goal first seen (prev null),
// as when a conversation loads.
export function goalAnnouncement(prev: Goal | null, next: Goal | null): string | null {
  if (!prev || !next) return null;
  const sameGoal = prev.generation === next.generation;
  // /goal resume keeps the objective and starts a new generation; /goal
  // <objective> starts a new goal.
  if (next.status === "active" && prev.status === "paused") {
    return prev.objective === next.objective ? "Goal resumed." : "Goal set.";
  }
  if (next.status === "active" && !sameGoal) return "Goal set.";
  if (prev.status === next.status) {
    if (sameGoal && next.status === "active" && !prev.waiting && next.waiting) {
      return `Goal waiting on ${next.waiting}.`;
    }
    if (sameGoal && next.wait_expired && next.wait_expired !== prev.wait_expired) {
      const minutes =
        next.wait_limit_minutes === 1 ? "1 minute" : `${next.wait_limit_minutes} minutes`;
      return `Goal stopped waiting on ${next.wait_expired} after ${minutes}.`;
    }
    return null;
  }
  if (next.status === "done") return "Goal accepted: the reviewer confirmed it is met.";
  if (next.status === "paused") return `Goal paused: ${next.reason}.`;
  if (next.status === "off") return "Goal stopped.";
  if (prev.status === "active" && next.status === "checking") {
    const on = next.reviewer_model ? ` on ${next.reviewer_model}` : "";
    return next.verify
      ? `Checking the work: the verify command, then a reviewer${on}.`
      : `Checking the work: a reviewer${on}.`;
  }
  if (sameGoal && prev.status === "checking" && next.status === "active") {
    return "Goal not accepted yet. The agent keeps working.";
  }
  return null;
}
