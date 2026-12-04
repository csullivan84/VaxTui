import assert from "node:assert/strict";
import { bashResultSummary, summarizeToolResult } from "./toolResultSummary";

// A failing go test: the header line names the exit status, which says
// "failed" itself and must not be quoted as the first error.
assert.equal(
  summarizeToolResult({
    text: "[command failed: exit status 1]\nok  \tpkg/a\t0.1s\n--- FAIL: TestBar (0.00s)\n    bar_test.go:12: want 2\nFAIL\n",
    hasError: true,
    exitCode: 1,
  }),
  "Summary: 4 lines, exit 1, first error: --- FAIL: TestBar (0.00s)",
);

// Compiler-style locations count as errors even without a keyword.
assert.equal(
  summarizeToolResult({
    text: "[command failed: exit status 2]\n# pkg\n./foo.go:12:3: undefined: bar",
    hasError: true,
    exitCode: 2,
  }),
  "Summary: 2 lines, exit 2, first error: ./foo.go:12:3: undefined: bar",
);

// The exit status comes from the header when display data lacks it.
assert.equal(
  summarizeToolResult({ text: "[command failed: exit status 3]\n", hasError: true }),
  "Summary: no output, exit 3",
);

// A passing run never quotes its "0 errors" line.
assert.equal(
  summarizeToolResult({ text: "lint: 0 errors\ndone\n", exitCode: 0 }),
  "Summary: 2 lines, exit 0",
);
assert.equal(summarizeToolResult({ text: "one line" }), "Summary: 1 line");
assert.equal(summarizeToolResult({ text: "" }), "Summary: no output");

// Large output: the header's line count and path, never the excerpt's count.
const large = [
  "[command failed: exit status 1]",
  "[output too large (1.2 MB, 21400 lines), saved to: /tmp/shelley-output-1/output]",
  "",
  "First lines:",
  "    1: building",
  "    2: error: missing file x.c",
  "",
  "...",
  "",
  "Last lines:",
  "21400: done",
].join("\n");
assert.equal(
  summarizeToolResult({ text: large, hasError: true, exitCode: 1 }),
  "Summary: 21400 lines, saved to /tmp/shelley-output-1/output, exit 1, first error: error: missing file x.c",
);
assert.equal(
  summarizeToolResult({
    text: "[output too large (3 MB, 2 lines), saved to: /tmp/o/output]",
    exitCode: 0,
  }),
  "Summary: 2 lines, saved to /tmp/o/output, exit 0",
);

// Cancelled: the outcome wins and nothing is quoted as an error.
assert.equal(
  summarizeToolResult({
    text: "partial\noutput failed here\n\nTool execution cancelled by user",
    hasError: true,
    cancelled: true,
  }),
  "Summary: 2 lines, cancelled",
);

// Background and returned jobs: the caller names the outcome, and a tail
// claims no total line count.
assert.equal(
  bashResultSummary({ text: "a\nb\nc", background: true }),
  "Summary: moved to the background",
);
assert.equal(
  bashResultSummary({ text: "x\npanic: boom", hasError: true, returnOutcome: "failed" }),
  "Summary: failed, first error: panic: boom",
);
assert.equal(
  bashResultSummary({
    text: "[command cancelled: context canceled]\nhalf\n\nTool execution cancelled by user",
    hasError: true,
  }),
  "Summary: 1 line, cancelled",
);
assert.equal(
  bashResultSummary({
    text: "[command failed: exit status 1]\nerror: no",
    hasError: true,
    exitCode: 1,
  }),
  "Summary: 1 line, exit 1, first error: error: no",
);
assert.equal(
  summarizeToolResult({
    text: "x\npanic: boom",
    hasError: true,
    outcome: "failed",
    countLines: false,
  }),
  "Summary: failed, first error: panic: boom",
);

// A failure with no recognisable error line still says it failed.
assert.equal(
  summarizeToolResult({ text: "nothing useful", hasError: true }),
  "Summary: 1 line, failed",
);

// ANSI colour is not quoted; long error lines are capped.
const long = "error: " + "x".repeat(300);
const capped = summarizeToolResult({ text: `\u001b[31m${long}\u001b[0m`, hasError: true });
assert.ok(capped.startsWith("Summary: 1 line, failed, first error: error: xxx"), capped);
assert.ok(!capped.includes("\u001b"), "no escape codes");
assert.ok(capped.endsWith("…"), "capped with an ellipsis");
assert.equal(capped.length, "Summary: 1 line, failed, first error: ".length + 120);

console.log("toolResultSummary tests passed");
