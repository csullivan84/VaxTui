/** The one line a tool result opens with: line count, outcome and first error. */

import { stripAnsi } from "../../../utils/ansi";
import { CANCELLED_SENTINEL, isCancelledToolResult } from "../../utils/toolStatus";

export interface ToolResultSummaryInput {
  /** The result text as the tool returned it (ANSI allowed). */
  text: string;
  hasError?: boolean;
  exitCode?: number | null;
  cancelled?: boolean;
  /** An outcome the caller knows better than the text, e.g. "moved to the background". */
  outcome?: string;
  /** False when the text is only a tail of the output, so no total is claimed. */
  countLines?: boolean;
}

const MAX_QUOTE = 120;
// bash.go: "[command failed: exit status N]" or "[command cancelled: …]" leads a failed result.
const COMMAND_HEADER = /^\[command (?:failed|cancelled): (.*)\]$/;
const EXIT_STATUS = /exit status (\d+)/;
// bash.go formatForegroundBashOutput.
const LARGE_HEADER = /^\[output too large \([^,]+, (\d+) lines?\), saved to: (.+)\]$/;
const EXCERPT_LINE = /^\s*\d+: /;
const ERROR_WORD = /\b(?:errors?|fail(?:ed|ure|s)?|panic|fatal|exception|traceback|cannot)\b/i;
// Compiler and test locations: "foo.go:12:3: undefined: bar".
const SOURCE_LOCATION = /^\S+\.\w+:\d+(?::\d+)?: /;

function plural(n: number): string {
  return n === 1 ? "1 line" : `${n} lines`;
}

function quote(line: string): string {
  return line.length <= MAX_QUOTE ? line : line.slice(0, MAX_QUOTE - 1) + "…";
}

export function summarizeToolResult(input: ToolResultSummaryInput): string {
  let lines = stripAnsi(input.text).replace(/\s+$/, "").split("\n");
  let exitCode = input.exitCode;
  const header = COMMAND_HEADER.exec(lines[0] ?? "");
  if (header) {
    lines = lines.slice(1);
    const status = EXIT_STATUS.exec(header[1]);
    if (typeof exitCode !== "number" && status) exitCode = Number(status[1]);
  }
  if (input.cancelled && lines.at(-1)?.trim() === CANCELLED_SENTINEL) {
    lines = lines.slice(0, -1);
    while (lines.length && !lines.at(-1)!.trim()) lines.pop();
  }

  const parts: string[] = [];
  const large = LARGE_HEADER.exec(lines[0] ?? "");
  if (large) {
    parts.push(`${plural(Number(large[1]))}, saved to ${large[2]}`);
    lines = lines.slice(1).map((line) => line.replace(EXCERPT_LINE, ""));
  } else if (input.countLines !== false) {
    const count = lines.length === 1 && !lines[0] ? 0 : lines.length;
    if (!count) parts.push("no output");
    else parts.push(plural(count));
  }

  if (input.cancelled) parts.push("cancelled");
  else if (input.outcome) parts.push(input.outcome);
  else if (typeof exitCode === "number") parts.push(`exit ${exitCode}`);
  else if (input.hasError) parts.push("failed");

  if (input.hasError && !input.cancelled) {
    const first = lines
      .map((line) => line.trim())
      .find((line) => ERROR_WORD.test(line) || SOURCE_LOCATION.test(line));
    if (first) parts.push(`first error: ${quote(first)}`);
  }
  return `Summary: ${parts.join(", ")}`;
}

/** A bash card's summary. A background job's text is only a tail, so it claims no count. */
export function bashResultSummary(opts: {
  text: string;
  hasError?: boolean;
  exitCode?: number;
  background?: boolean;
  /** A returned job's state, e.g. "failed"; the text is its log's tail. */
  returnOutcome?: string;
}): string {
  if (opts.returnOutcome || opts.background) {
    return summarizeToolResult({
      text: opts.text,
      hasError: opts.hasError,
      outcome: opts.returnOutcome ?? "moved to the background",
      countLines: false,
    });
  }
  return summarizeToolResult({
    text: opts.text,
    hasError: opts.hasError,
    exitCode: opts.exitCode,
    cancelled: !!opts.hasError && isCancelledToolResult(opts.text),
  });
}
