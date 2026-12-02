// A held announcement (announceA11y with { hold: true }) is kept for a few
// seconds, so the one that follows at once is spoken after it, not instead of
// it: the status region holds one message at a time, and a goal's "accepted"
// would otherwise be replaced by "Agent working".

export const HOLD_MS = 3000;

export interface HeldAnnouncement {
  text: string;
  until: number;
}

// The text to speak for an announcement arriving at nowMs, and the held entry
// to keep. A live held entry is joined in front of the new text and then ends,
// unless the new announcement holds as well.
export function holdAnnouncement(
  held: HeldAnnouncement | null,
  next: { text: string; hold?: boolean },
  nowMs: number,
): { text: string; held: HeldAnnouncement | null } {
  if (!next.text) return { text: "", held };
  const text = held && nowMs < held.until ? `${held.text} ${next.text}` : next.text;
  return { text, held: next.hold ? { text, until: nowMs + HOLD_MS } : null };
}
