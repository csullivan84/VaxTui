import type { NotificationEvent } from "../../../types";
import { isChannelEnabled } from "../preferences";

// Short synthesized tones for how a turn ended: done, error, or waiting on
// you (a goal paused for you). A notification channel, off until turned on
// (Notifications, or the command palette). They add to speech, never replace
// it: under 250 ms, quiet, and told apart by contour, not pitch alone.

export type SoundKind = "done" | "error" | "waiting";

export const SOUND_NAMES: Record<SoundKind, string> = {
  done: "Done",
  error: "Error",
  waiting: "Waiting on you",
};

export interface Tone {
  frequency: number;
  start: number; // seconds
  duration: number; // seconds
}

export const SOUND_TONES: Record<SoundKind, Tone[]> = {
  // Rising.
  done: [
    { frequency: 660, start: 0, duration: 0.09 },
    { frequency: 880, start: 0.1, duration: 0.12 },
  ],
  // Falling, low.
  error: [
    { frequency: 330, start: 0, duration: 0.1 },
    { frequency: 220, start: 0.11, duration: 0.13 },
  ],
  // A repeated double tap.
  waiting: [
    { frequency: 523, start: 0, duration: 0.06 },
    { frequency: 523, start: 0.12, duration: 0.06 },
  ],
};

const VOLUME = 0.06;

export function soundForEvent(event: NotificationEvent): SoundKind | null {
  if (event.type === "agent_error") return "error";
  if (event.type !== "agent_done") return null;
  const outcome = event.payload?.outcome;
  return outcome === "error" || outcome === "waiting" ? outcome : "done";
}

let context: AudioContext | null = null;

function audio(): AudioContext {
  context ??= new AudioContext();
  // Browsers refuse until a user gesture; the next one retries.
  if (context.state === "suspended") context.resume().catch(() => {});
  return context;
}

export function playSound(kind: SoundKind): void {
  const ctx = audio();
  const at = ctx.currentTime;
  for (const tone of SOUND_TONES[kind]) {
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = "sine";
    osc.frequency.value = tone.frequency;
    const start = at + tone.start;
    const end = start + tone.duration;
    gain.gain.setValueAtTime(0, start);
    gain.gain.linearRampToValueAtTime(VOLUME, start + 0.01);
    gain.gain.linearRampToValueAtTime(0, end);
    osc.connect(gain).connect(ctx.destination);
    osc.start(start);
    osc.stop(end);
  }
}

// Browsers start audio suspended until a user gesture; after a reload the
// first key press or click resumes it, so a later turn end can play.
export function unlockSoundsOnGesture(): void {
  const unlock = () => {
    if (isChannelEnabled("sound")) audio();
  };
  window.addEventListener("pointerdown", unlock, { capture: true });
  window.addEventListener("keydown", unlock, { capture: true });
}

const LAST_PLAYED_KEY = "shelley-sound-last-played";

// Each open tab gets every turn end; the first to claim it plays it.
export function claimSound(key: string, storage: Pick<Storage, "getItem" | "setItem">): boolean {
  if (storage.getItem(LAST_PLAYED_KEY) === key) return false;
  storage.setItem(LAST_PLAYED_KEY, key);
  return true;
}

export function soundNotificationHandler(event: NotificationEvent): void {
  const kind = soundForEvent(event);
  if (!kind) return;
  const key = `${event.conversation_id}:${event.timestamp}`;
  const play = () => {
    // A tab that cannot play yet (reloaded, no key press or click since)
    // leaves the turn end to a tab that can.
    if (audio().state !== "running") return;
    if (claimSound(key, localStorage)) playSound(kind);
  };
  // The lock makes check-then-claim atomic across tabs.
  if (navigator.locks) void navigator.locks.request(LAST_PLAYED_KEY, play);
  else play();
}
