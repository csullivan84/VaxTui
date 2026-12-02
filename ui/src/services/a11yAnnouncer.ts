// Static imports: with code splitting, import() of these would fetch a chunk
// from the server before a tool announcement could speak.
import { isToolAnnouncementMuted } from "./a11yPreferences";
import { recordA11yTrace } from "./a11yTrace";

export type A11yPoliteness = "polite" | "assertive";

export const A11Y_ANNOUNCE_EVENT = "shelley:a11y-announce";

export interface A11yAnnouncementDetail {
  text: string;
  politeness: A11yPoliteness;
  /** Keep this text for a few seconds: an announcement that follows at once is spoken after it. */
  hold?: boolean;
}

/** Sends one message through the app-level StatusAnnouncer. */
export function announceA11y(
  text: string,
  politeness: A11yPoliteness = "polite",
  options?: { hold?: boolean },
) {
  if (!text || typeof window === "undefined") return;
  // Deferred, so a trace storage failure never stops the announcement.
  void Promise.resolve().then(() => recordA11yTrace("announcement", `${politeness}: ${text}`));
  window.dispatchEvent(
    new CustomEvent<A11yAnnouncementDetail>(A11Y_ANNOUNCE_EVENT, {
      detail: { text, politeness, hold: options?.hold },
    }),
  );
}

/** Announces tool activity unless the user muted that tool in accessibility preferences. */
export async function announceToolA11y(
  toolName: string,
  text: string,
  politeness: A11yPoliteness = "polite",
) {
  if (!isToolAnnouncementMuted(toolName)) announceA11y(text, politeness);
}
