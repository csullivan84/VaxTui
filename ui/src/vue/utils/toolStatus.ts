// The loop appends this sentinel as the final line of a tool result when
// the user cancels an in-progress tool (see cancelledToolResultText in
// loop/loop.go). Preserved tool output may precede it, so check that
// the result *ends with* the sentinel rather than merely contains it —
// otherwise output that happens to mention the phrase (e.g. grepping the
// codebase for it) would render as cancelled.
export const CANCELLED_SENTINEL = "Tool execution cancelled by user";

export function isCancelledToolResult(text: string): boolean {
  return text.trimEnd().endsWith(CANCELLED_SENTINEL);
}

/** Outcome suffix for a tool card's accessible toggle name, e.g. ", failed". */
export function toolOutcomeSuffix(isComplete: boolean, hasError?: boolean): string {
  if (!isComplete) return "";
  return hasError ? ", failed" : ", succeeded";
}
