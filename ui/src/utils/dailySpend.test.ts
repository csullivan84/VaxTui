import assert from "node:assert/strict";
import {
  dailySpendLimitAnnouncement,
  spendAnnouncement,
  spendNoticeText,
  spendSummary,
} from "./dailySpend";

const status = (spent: number, limit: number, level = "", day = "2026-12-04") => ({
  day,
  spent_usd: spent,
  limit_usd: limit,
  level,
});

// Figures are always labelled as estimates.
assert.equal(spendSummary(status(3.2, 10)), "Today: an estimated $3.20 of $10.00.");
assert.equal(spendSummary(status(3.2, 0)), "Today: an estimated $3.20. No limit.");
assert.equal(
  spendNoticeText(status(8.1, 10, "warning")),
  "Nearing the daily spend limit: an estimated $8.10 of $10.00 today.",
);
assert.equal(
  spendNoticeText(status(10.12, 10, "limit")),
  "Daily spend limit reached: an estimated $10.12 of $10.00 today. New model requests are refused until the limit is raised or the day ends.",
);

// The warning is polite and the limit assertive, each spoken once a day.
const warn = spendAnnouncement(status(8.1, 10, "warning"), null);
assert.equal(warn?.politeness, "polite");
assert.equal(warn?.text, spendNoticeText(status(8.1, 10, "warning")));
assert.equal(spendAnnouncement(status(8.5, 10, "warning"), warn!.spoken), null);
const limit = spendAnnouncement(status(10.12, 10, "limit"), warn!.spoken);
assert.equal(limit?.politeness, "assertive");
assert.equal(spendAnnouncement(status(10.5, 10, "limit"), limit!.spoken), null);
// Raising the limit back under it the same day stays quiet; a new day speaks again.
assert.equal(spendAnnouncement(status(10.5, 12, "warning"), limit!.spoken), null);
assert.equal(
  spendAnnouncement(status(8.1, 10, "warning", "2026-12-05"), limit!.spoken)?.politeness,
  "polite",
);
// Below the warning nothing is said.
assert.equal(spendAnnouncement(status(1, 10), null), null);

// Saving the setting says what it now is, with today's estimate.
assert.equal(
  dailySpendLimitAnnouncement(status(3.2, 10)),
  "Daily spend limit set to $10.00. Today: an estimated $3.20 of $10.00.",
);
assert.equal(
  dailySpendLimitAnnouncement(status(3.2, 0)),
  "Daily spend limit removed. Today: an estimated $3.20. No limit.",
);

console.log("dailySpend tests passed");
