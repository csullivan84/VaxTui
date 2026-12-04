import { onScopeDispose, watch, type Ref } from "vue";
import { A11Y_ANNOUNCE_EVENT, announceA11y } from "../../services/a11yAnnouncer";
import { getProgressMinutes } from "../../services/a11yPreferences";

const CHECK_MS = 15_000;

// While the agent works, says how the turn is going after each stretch of
// the chosen minutes (screen reader preferences; off by default) in which
// nothing else was spoken. Silent in a hidden tab. The text is transient:
// held back while the transcript is being read, it is dropped, not replayed.
// turnStartedAt gives when the running turn began, where the transcript shows
// it (a reload or a switch mid-turn); null means it starts now.
export function watchProgressSpeech(
  agentWorking: Ref<boolean>,
  turnStartedAt: () => number | null,
  describe: (turnMs: number) => string,
) {
  let startedAt = 0;
  let lastSpokenAt = 0;
  let timer: ReturnType<typeof setInterval> | null = null;
  const heard = () => {
    lastSpokenAt = Date.now();
  };
  window.addEventListener(A11Y_ANNOUNCE_EVENT, heard);

  function check() {
    const minutes = getProgressMinutes();
    if (!minutes || document.hidden) return;
    const now = Date.now();
    if (now - lastSpokenAt < minutes * 60_000) return;
    announceA11y(describe(now - startedAt), "polite", { transient: true });
    lastSpokenAt = now;
  }
  function stop() {
    if (timer !== null) clearInterval(timer);
    timer = null;
  }
  watch(
    agentWorking,
    (working) => {
      stop();
      if (!working) return;
      const now = Date.now();
      startedAt = Math.min(turnStartedAt() ?? now, now);
      lastSpokenAt = now;
      timer = setInterval(check, CHECK_MS);
    },
    { immediate: true },
  );
  onScopeDispose(() => {
    stop();
    window.removeEventListener(A11Y_ANNOUNCE_EVENT, heard);
  });
}
