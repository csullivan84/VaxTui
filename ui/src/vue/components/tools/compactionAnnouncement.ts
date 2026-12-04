/** What VoiceOver hears when a compact_in_place call finishes. */

const COMPACTED = /^Compacted: (\d+) collapsed, (\d+) trimmed; history ~(\d+) -> ~(\d+) tokens\./;
const SKIPPED = /^Skipped; history ~(\d+) -> ~\d+ tokens\./;

function tokens(n: string): string {
  return Number(n).toLocaleString("en-US");
}

/** Null for the routine "index" action, which only lists the context. */
export function compactionAnnouncement(
  action: string | undefined,
  result: string,
  hasError: boolean | undefined,
): string | null {
  if (action !== "compact") return null;
  if (hasError) return "Compaction failed.";
  const compacted = COMPACTED.exec(result);
  if (compacted) {
    const [, collapsed, trimmed, before, after] = compacted;
    return `Context compacted: ${collapsed} collapsed, ${trimmed} trimmed, about ${tokens(before)} to ${tokens(after)} tokens.`;
  }
  const skipped = SKIPPED.exec(result);
  if (skipped) return `Compaction skipped, about ${tokens(skipped[1])} tokens.`;
  return "Context compacted.";
}
