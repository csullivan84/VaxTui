const SCREEN_READER_MODE_KEY = "shelley-screen-reader-mode";
const A11Y_STRICT_KEY = "shelley-a11y-strict";
const MUTED_TOOL_ANNOUNCEMENTS_KEY = "shelley-muted-tool-announcements";
const SEND_KEYSTROKE_KEY = "shelley-send-keystroke";
const PROGRESS_MINUTES_KEY = "shelley-a11y-progress-minutes";
const HERD_ANNOUNCEMENTS_MUTED_KEY = "shelley-herd-announcements-muted";

export type SendKeystroke = "enter" | "modifier-enter";

/**
 * When on, tool/terminal bodies stay expanded and auto-expand on completion.
 * VaxTui default: ON unless the user has explicitly turned it off ("0").
 * Absent key = first visit / default-on (not the same as opt-out).
 */
export function getScreenReaderMode(): boolean {
  if (getA11yStrict()) return true;
  const v = localStorage.getItem(SCREEN_READER_MODE_KEY);
  if (v === null) return true; // out-of-the-box default for this fork
  return v === "1";
}

/** Client-side feature flag: force screen-reader-first defaults for this browser. */
export function getA11yStrict(): boolean {
  return localStorage.getItem(A11Y_STRICT_KEY) === "1";
}

export function setA11yStrict(on: boolean): void {
  if (on) localStorage.setItem(A11Y_STRICT_KEY, "1");
  else localStorage.removeItem(A11Y_STRICT_KEY);
  if (on) localStorage.setItem(SCREEN_READER_MODE_KEY, "1");
}

export function getMutedToolAnnouncements(): string[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(MUTED_TOOL_ANNOUNCEMENTS_KEY) || "[]");
    return Array.isArray(parsed)
      ? parsed.filter((name): name is string => typeof name === "string")
      : [];
  } catch {
    return [];
  }
}

export function setToolAnnouncementMuted(toolName: string, muted: boolean): void {
  const names = new Set(getMutedToolAnnouncements());
  if (muted) names.add(toolName);
  else names.delete(toolName);
  if (names.size) localStorage.setItem(MUTED_TOOL_ANNOUNCEMENTS_KEY, JSON.stringify([...names]));
  else localStorage.removeItem(MUTED_TOOL_ANNOUNCEMENTS_KEY);
}

export function isToolAnnouncementMuted(toolName: string): boolean {
  return getMutedToolAnnouncements().includes(toolName);
}

export function setScreenReaderMode(on: boolean): void {
  // Persist both sides so "off" is explicit and survives default-on.
  localStorage.setItem(SCREEN_READER_MODE_KEY, on ? "1" : "0");
}

export function getSendKeystroke(): SendKeystroke {
  return localStorage.getItem(SEND_KEYSTROKE_KEY) === "modifier-enter" ? "modifier-enter" : "enter";
}

export function setSendKeystroke(value: SendKeystroke): void {
  localStorage.setItem(SEND_KEYSTROKE_KEY, value);
  window.dispatchEvent(new CustomEvent("shelley:send-keystroke-change", { detail: value }));
}

/** Spoken progress during long turns: minutes of silence before it speaks, 0 = off (the default). */
export const PROGRESS_MINUTES = [0, 2, 5, 10] as const;
export type ProgressMinutes = (typeof PROGRESS_MINUTES)[number];

export function getProgressMinutes(): ProgressMinutes {
  const value = Number(localStorage.getItem(PROGRESS_MINUTES_KEY));
  return PROGRESS_MINUTES.find((m) => m === value) ?? 0;
}

export function setProgressMinutes(value: ProgressMinutes): void {
  if (value) localStorage.setItem(PROGRESS_MINUTES_KEY, String(value));
  else localStorage.removeItem(PROGRESS_MINUTES_KEY);
}

export function progressMinutesLabel(value: ProgressMinutes): string {
  return value ? `Spoken progress after ${value} minutes without speech` : "Spoken progress off";
}

/** Herd exits, prompts and linked conversations needing you are spoken unless muted. */
export function getHerdAnnouncementsMuted(): boolean {
  return localStorage.getItem(HERD_ANNOUNCEMENTS_MUTED_KEY) === "1";
}

export function setHerdAnnouncementsMuted(muted: boolean): void {
  if (muted) localStorage.setItem(HERD_ANNOUNCEMENTS_MUTED_KEY, "1");
  else localStorage.removeItem(HERD_ANNOUNCEMENTS_MUTED_KEY);
}
