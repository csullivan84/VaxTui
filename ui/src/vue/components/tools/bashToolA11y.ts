/** Pure helpers for BashTool accessibility labels and announcements. */

import type { BackgroundJobOutcome } from "../../../utils/messageSource";

export function shortCommand(command: string, maxLen = 80): string {
  const oneLine = command.replace(/\s+/g, " ").trim();
  if (oneLine.length <= maxLen) return oneLine;
  return oneLine.slice(0, maxLen) + "…";
}

/** Region label always available to screen readers (collapsed or expanded). */
export function terminalOutputLabel(command: string): string {
  const cmd = shortCommand(command) || "command";
  return `Terminal output for \`${cmd}\``;
}

export function terminalToggleLabel(expanded: boolean, command: string): string {
  const cmd = shortCommand(command) || "command";
  return expanded
    ? `Collapse terminal output for \`${cmd}\``
    : `Expand terminal output for \`${cmd}\``;
}

export type BashCompletionKind = "success" | "error" | "cancelled" | "background";

export function bashCompletionAnnouncement(
  command: string,
  kind: BashCompletionKind,
  exitCode?: number | null,
): string {
  const cmd = shortCommand(command) || "command";
  if (kind === "cancelled") return `Command cancelled: \`${cmd}\``;
  if (kind === "background") return `Command moved to the background: \`${cmd}\``;
  if (kind === "error") {
    const code = typeof exitCode === "number" ? `, exit code ${exitCode}` : "";
    return `Command failed${code}: \`${cmd}\``;
  }
  return `Command finished: \`${cmd}\``;
}

/** A background job's end, as it arrives. Null for a job the user stopped:
 *  stopping it already said so. */
export function backgroundJobOutcomeAnnouncement(
  outcome: BackgroundJobOutcome,
): { text: string; politeness: "polite" | "assertive" } | null {
  if (outcome.stoppedByUser) return null;
  const cmd = shortCommand(outcome.command) || "command";
  if (outcome.exitCode === null) {
    return { text: `Background job lost: \`${cmd}\``, politeness: "assertive" };
  }
  const ok = outcome.exitCode === 0;
  return {
    text: `Background job ${ok ? "finished" : "failed"}, exit ${outcome.exitCode}: \`${cmd}\``,
    politeness: ok ? "polite" : "assertive",
  };
}

export function completionKind(
  hasError: boolean | undefined,
  cancelled: boolean,
  background = false,
): BashCompletionKind {
  if (cancelled) return "cancelled";
  if (background) return "background";
  if (hasError) return "error";
  return "success";
}
