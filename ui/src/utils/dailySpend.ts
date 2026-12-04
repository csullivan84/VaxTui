// The daily spend limit (daily_spend_limit_usd; see models/spend.go): what the
// notice, the settings field and VoiceOver say about today's estimated spend.
import type { DailySpendStatus } from "../generated-types";

const usd = (n: number) => `$${n.toFixed(2)}`;

/** The settings field's line about today. */
export function spendSummary(s: DailySpendStatus): string {
  return s.limit_usd > 0
    ? `Today: an estimated ${usd(s.spent_usd)} of ${usd(s.limit_usd)}.`
    : `Today: an estimated ${usd(s.spent_usd)}. No limit.`;
}

/** What VoiceOver hears after the limit is saved. */
export function dailySpendLimitAnnouncement(s: DailySpendStatus): string {
  const set = s.limit_usd
    ? `Daily spend limit set to ${usd(s.limit_usd)}.`
    : "Daily spend limit removed.";
  return `${set} ${spendSummary(s)}`;
}

/** The notice shown from the warning on; "" below it. */
export function spendNoticeText(s: DailySpendStatus): string {
  const figures = `an estimated ${usd(s.spent_usd)} of ${usd(s.limit_usd)} today`;
  if (s.level === "limit") {
    return `Daily spend limit reached: ${figures}. New model requests are refused until the limit is raised or the day ends.`;
  }
  if (s.level === "warning") return `Nearing the daily spend limit: ${figures}.`;
  return "";
}

const rank: Record<string, number> = { "": 0, warning: 1, limit: 2 };

/**
 * What to speak for status, given `spoken` ("day:level", the highest level
 * already spoken that day, or null): the warning politely and the limit
 * assertively, each once a day. `spoken` in the result is the value to keep.
 */
export function spendAnnouncement(
  s: DailySpendStatus,
  spoken: string | null,
): { text: string; politeness: "polite" | "assertive"; spoken: string } | null {
  const [day, level = ""] = (spoken ?? "").split(":");
  const done = day === s.day ? (rank[level] ?? 0) : 0;
  if ((rank[s.level] ?? 0) <= done) return null;
  return {
    text: spendNoticeText(s),
    politeness: s.level === "limit" ? "assertive" : "polite",
    spoken: `${s.day}:${s.level}`,
  };
}
