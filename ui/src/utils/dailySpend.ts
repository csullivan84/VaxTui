// The daily spend limit (daily_spend_limit_usd; see models/spend.go): what the
// notice, the settings field and VoiceOver say about today's estimated spend.
import type { DailySpendStatus } from "../generated-types";

const usd = (n: number) => `$${n.toFixed(2)}`;

/** The settings field's line about today, with any replies it leaves out. */
export function spendSummary(s: DailySpendStatus): string {
  const today =
    s.limit_usd > 0
      ? `Today: an estimated ${usd(s.spent_usd)} of ${usd(s.limit_usd)}.`
      : `Today: an estimated ${usd(s.spent_usd)}. No limit.`;
  if (!s.unpriced) return today;
  return s.unpriced === 1
    ? `${today} 1 reply had no known price and is not counted.`
    : `${today} ${s.unpriced} replies had no known price and are not counted.`;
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
 * "day:limit:level": what a spoken announcement or a dismissed notice is
 * kept against. A raised limit is a new budget, so it warns again.
 */
export function spendNoticeKey(s: DailySpendStatus): string {
  return `${s.day}:${s.limit_usd}:${s.level}`;
}

/**
 * What to speak for status, given `spoken` (the spendNoticeKey of the
 * highest level already spoken, or null; the earlier "day:level" form counts
 * for any limit that day): the warning politely and the limit assertively,
 * each once a day per limit. `spoken` in the result is the value to keep.
 */
export function spendAnnouncement(
  s: DailySpendStatus,
  spoken: string | null,
): { text: string; politeness: "polite" | "assertive"; spoken: string } | null {
  const parts = (spoken ?? "").split(":");
  const [day, limit, level = ""] = parts.length === 2 ? [parts[0], "", parts[1]] : parts;
  const sameBudget = day === s.day && (limit === "" || Number(limit) === s.limit_usd);
  const done = sameBudget ? (rank[level] ?? 0) : 0;
  if ((rank[s.level] ?? 0) <= done) return null;
  return {
    text: spendNoticeText(s),
    politeness: s.level === "limit" ? "assertive" : "polite",
    spoken: spendNoticeKey(s),
  };
}
