// A /check second reader's row (server/check.go): its text, whether the
// check could not run, and what VoiceOver hears when it arrives.
import type { Message } from "../types";

type CheckRow = Pick<Message, "llm_data" | "user_data">;

function parse(value: unknown): Record<string, unknown> | null {
  if (!value) return null;
  try {
    return typeof value === "string" ? JSON.parse(value) : (value as Record<string, unknown>);
  } catch {
    return null;
  }
}

export function checkMessage(message: CheckRow): { text: string; failed: boolean } {
  const content = parse(message.llm_data)?.Content as { Text?: string }[] | undefined;
  return {
    text: content?.[0]?.Text?.trim() ?? "",
    failed: parse(message.user_data)?.failed === true,
  };
}

// The first line, "Check: 2 figures differ."; a failure is urgent.
export function checkAnnouncement(message: CheckRow): { text: string; urgent: boolean } | null {
  const { text, failed } = checkMessage(message);
  if (!text) return null;
  return { text: text.split("\n")[0], urgent: failed };
}
