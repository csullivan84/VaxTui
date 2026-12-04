import { runningWorkPhrase, type RunningWorkCounts } from "../../utils/runningWork";

// Spoken progress for a long turn: what runs and for how long, said in words
// ("4 minutes", not "4m 03s", which reads badly aloud). No model calls.

function unit(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? "" : "s"}`;
}

export function spokenDuration(ms: number): string {
  const minutes = Math.floor(ms / 60_000);
  if (minutes < 1) return "under a minute";
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (!hours) return unit(minutes, "minute");
  return rest ? `${unit(hours, "hour")} ${unit(rest, "minute")}` : unit(hours, "hour");
}

export function progressAnnouncement({
  turnMs,
  tool,
  work,
}: {
  turnMs: number;
  tool?: { headline: string; ms: number } | null;
  work: RunningWorkCounts;
}): string {
  const parts = [`Still working, ${spokenDuration(turnMs)}.`];
  if (tool) parts.push(`Running ${tool.headline}, ${spokenDuration(tool.ms)}.`);
  const waiting = runningWorkPhrase(work);
  if (waiting) parts.push(`${waiting} running.`);
  return parts.join(" ");
}
