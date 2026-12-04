import assert from "node:assert/strict";
import {
  dailySpendLimitAnnouncement,
  spendAnnouncement,
  spendNoticeKey,
  spendNoticeText,
  spendSummary,
} from "./dailySpend";

const status = (spent: number, limit: number, level = "", day = "2026-12-04", unpriced = 0) => ({
  day,
  spent_usd: spent,
  limit_usd: limit,
  level,
  unpriced,
});

// Figures are always labelled as estimates.
assert.equal(spendSummary(status(3.2, 10)), "Today: an estimated $3.20 of $10.00.");
assert.equal(spendSummary(status(3.2, 0)), "Today: an estimated $3.20. No limit.");
// Replies with no known price are said, since they are not in the figure.
assert.equal(
  spendSummary(status(3.2, 10, "", "2026-12-04", 3)),
  "Today: an estimated $3.20 of $10.00. 3 replies had no known price and are not counted.",
);
assert.equal(
  spendSummary(status(0, 0, "", "2026-12-04", 1)),
  "Today: an estimated $0.00. No limit. 1 reply had no known price and is not counted.",
);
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
// A raised limit is a new budget: nearing and reaching it are spoken again
// the same day, once each.
const raisedWarn = spendAnnouncement(status(10.5, 12, "warning"), limit!.spoken);
assert.equal(raisedWarn?.politeness, "polite");
const raisedLimit = spendAnnouncement(status(12.1, 12, "limit"), raisedWarn!.spoken);
assert.equal(raisedLimit?.politeness, "assertive");
assert.equal(spendAnnouncement(status(12.3, 12, "limit"), raisedLimit!.spoken), null);
// A value kept by the earlier "day:level" form still counts for that day.
assert.equal(spendAnnouncement(status(10.5, 10, "limit"), "2026-12-04:limit"), null);
// The notice's dismissal is per day, limit and level.
assert.notEqual(
  spendNoticeKey(status(10.5, 10, "limit")),
  spendNoticeKey(status(12.1, 12, "limit")),
);
// A new day speaks again.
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
