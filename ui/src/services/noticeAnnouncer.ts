// Speaks a notice's title once per episode, and once more if it escalates.
// Notices are re-sent on every stream reconnect and re-rendered whenever the
// chat remounts, so the record lives here rather than in a component.
import { announceA11y } from "./a11yAnnouncer";

const spoken = new Map<string, { episode: string; critical: boolean }>();

/** key names the notice (e.g. "resource:disk"); episode changes when a new episode starts. */
export function announceNotice(
  key: string,
  episode: string | number,
  critical: boolean,
  title: string,
): void {
  const id = String(episode);
  const prev = spoken.get(key);
  if (prev && prev.episode === id && (prev.critical || !critical)) return;
  spoken.set(key, { episode: id, critical });
  announceA11y(title, critical ? "assertive" : "polite");
}
