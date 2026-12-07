<!-- Visually hidden live regions for VoiceOver / screen readers.
     Announces agent working/idle, stream connection faults, and app-wide
     a11y events across two persistent, never-aria-hidden channels (polite
     and assertive) so Safari/VoiceOver retains AX live-region registration
     and polite updates never clobber assertive alerts. -->
<template>
  <div class="sr-only" data-testid="status-announcer">
    <div
      ref="politeRef"
      id="turn-completion-summary"
      tabindex="-1"
      aria-live="polite"
      aria-atomic="true"
      data-testid="status-announcer-polite"
    >
      {{ politeAnnouncement }}
    </div>
    <div
      aria-live="assertive"
      aria-atomic="true"
      data-testid="status-announcer-assertive"
    >
      {{ assertiveAnnouncement }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch, type Ref } from "vue";
import { A11Y_ANNOUNCE_EVENT, type A11yAnnouncementDetail } from "../../services/a11yAnnouncer";
import { holdAnnouncement, type HeldAnnouncement } from "../../utils/heldAnnouncement";
import {
  agentAnnouncement,
  errorAnnouncement,
  interruptedAnnouncement,
  streamAnnouncement,
  type Announcement,
  type Politeness,
  type StreamStatus,
  type ToolTurnStats,
} from "./statusAnnouncer";

const props = withDefaults(
  defineProps<{
    /** False while ChatInterface is unmounted (e.g. Herds route); suppresses
     *  chat-scoped prop watchers without dropping global events or stream status. */
    chatActive?: boolean;
    agentWorking?: boolean;
    interrupted?: boolean;
    streamStatus?: StreamStatus;
    error?: string | null;
    /** Tool cards that finished during the turn that just ended. */
    toolsCompleted?: number;
    /** Plain-text preview of the assistant response that just completed. */
    assistantPreview?: string;
    /** When true, turn ended via user cancel — do not say "finished". */
    turnCancelled?: boolean;
    /** Succeeded/failed tool breakdown for the turn that just ended. */
    toolStats?: ToolTurnStats | null;
    /** Working subagents cancelled with the parent turn. */
    cancelledSubagents?: number;
    /** Delegated work still running, e.g. "2 tasks"; said when the turn ends. */
    stillRunning?: string;
  }>(),
  {
    chatActive: true,
    agentWorking: false,
    streamStatus: "connected",
    interrupted: false,
    error: null,
    toolsCompleted: 0,
    assistantPreview: "",
    turnCancelled: false,
    toolStats: null,
    cancelledSubagents: 0,
    stillRunning: "",
  },
);

const politeRef = ref<HTMLElement | null>(null);
const politeAnnouncement = ref("");
const assertiveAnnouncement = ref("");

/** Delay between clearing and writing a live region so Safari/VoiceOver sees
 *  distinct mutations across paint frames and re-fires repeated phrases. */
const COMMIT_DELAY_MS = 30;
/** Clears spoken text after VO has had a chance to read it, so reverse-tab
 *  navigation does not re-encounter turn artifacts minutes later. Kept long
 *  enough for browser-notification hash focus (#turn-completion-summary). */
const CLEAR_AFTER_MS = 8000;

interface LiveChannel {
  text: Ref<string>;
  version: number;
  commitTimer: ReturnType<typeof setTimeout> | null;
  clearTimer: ReturnType<typeof setTimeout> | null;
}

const channels: Record<Politeness, LiveChannel> = {
  polite: { text: politeAnnouncement, version: 0, commitTimer: null, clearTimer: null },
  assertive: { text: assertiveAnnouncement, version: 0, commitTimer: null, clearTimer: null },
};

let suspended = false;
let pending: (Announcement & { hold?: boolean }) | null = null;
let held: HeldAnnouncement | null = null;
let wasChatActive = props.chatActive;

watch(
  () => props.chatActive,
  (active) => {
    wasChatActive = active;
  },
  { flush: "post" },
);

function cancelTimers(channel: LiveChannel) {
  if (channel.commitTimer !== null) {
    clearTimeout(channel.commitTimer);
    channel.commitTimer = null;
  }
  if (channel.clearTimer !== null) {
    clearTimeout(channel.clearTimer);
    channel.clearTimer = null;
  }
}

function clearChannel(politeness: Politeness) {
  const channel = channels[politeness];
  channel.version++;
  cancelTimers(channel);
  channel.text.value = "";
}

function scheduleClear(politeness: Politeness, version: number) {
  const channel = channels[politeness];
  if (channel.clearTimer !== null) clearTimeout(channel.clearTimer);
  channel.clearTimer = setTimeout(() => {
    channel.clearTimer = null;
    // Do not wipe the polite region while the user is focused on the summary (notification click).
    if (politeness === "polite" && document.activeElement?.id === "turn-completion-summary") return;
    if (version === channel.version) channel.text.value = "";
  }, CLEAR_AFTER_MS);
}

function apply(
  announced: (Announcement & { hold?: boolean; transient?: boolean; immediate?: boolean }) | null,
) {
  if (!announced) return;

  // Never suspend assertive alerts or direct user-action feedback.
  const maySuspend = announced.politeness === "polite" && !announced.immediate;
  if (suspended && maySuspend) {
    // Spoken progress is stale by the time reading ends: drop it.
    if (!announced.transient) pending = announced;
    return;
  }

  let nextText = announced.text;
  if (announced.politeness === "polite") {
    // A held announcement (a goal change) is spoken ahead of the one that follows at once.
    const spoken = holdAnnouncement(held, announced, Date.now());
    held = spoken.held;
    nextText = spoken.text;
  }

  const channel = channels[announced.politeness];
  const version = ++channel.version;
  cancelTimers(channel);
  // Clear then set across a timer so repeated identical phrases re-fire in Safari VO.
  channel.text.value = "";
  if (!nextText) return;

  channel.commitTimer = setTimeout(() => {
    channel.commitTimer = null;
    if (version === channel.version) {
      channel.text.value = nextText;
      scheduleClear(announced.politeness, version);
    }
  }, COMMIT_DELAY_MS);
}

watch(
  () => props.agentWorking,
  (working, wasWorking) => {
    if (!props.chatActive || !wasChatActive) return;
    // An interrupted turn did not finish successfully. Its dedicated watcher
    // speaks the recovery action, including when interruption and idle arrive together.
    if (!working && props.interrupted) return;
    // On finish, wait a tick so the parent can set tool stats before we speak.
    if (!working && wasWorking) {
      void nextTick(() => {
        if (!props.chatActive) return;
        apply(
          agentAnnouncement(
            working,
            wasWorking,
            props.toolsCompleted,
            props.assistantPreview,
            props.turnCancelled,
            props.toolStats,
            props.cancelledSubagents,
            props.stillRunning,
          ),
        );
      });
      return;
    }
    apply(
      agentAnnouncement(
        working,
        wasWorking,
        props.toolsCompleted,
        props.assistantPreview,
        props.turnCancelled,
        props.toolStats,
        props.cancelledSubagents,
      ),
    );
  },
);

watch(
  () => props.interrupted,
  (interrupted, previous) => {
    if (!props.chatActive || !wasChatActive) return;
    apply(interruptedAnnouncement(interrupted, previous));
  },
  { immediate: true },
);

watch(
  () => props.streamStatus,
  (status, prev) => {
    apply(streamAnnouncement(status, prev));
  },
);

watch(
  () => props.error,
  (err, prev) => {
    if (!props.chatActive || !wasChatActive) return;
    if (!err && prev) {
      clearChannel("assertive");
      return;
    }
    apply(errorAnnouncement(err, prev));
  },
);

function onA11yAnnouncement(event: Event) {
  const detail = (event as CustomEvent<A11yAnnouncementDetail>).detail;
  if (detail?.text) apply(detail);
}

// Reading the transcript holds background announcements back. Live controls
// inside it (the running work strip, marked data-a11y-live) are not reading:
// their results must be heard at once.
function reviewingTranscript(el: Element | null): boolean {
  return !!el?.closest("[data-a11y-transcript]") && !el.closest("[data-a11y-live]");
}

function onFocusIn(event: FocusEvent) {
  if (reviewingTranscript(event.target as Element | null)) suspended = true;
}

function onFocusOut() {
  queueMicrotask(() => {
    if (reviewingTranscript(document.activeElement)) return;
    if (!suspended) return;
    suspended = false;
    if (pending) {
      const catchUp = pending;
      pending = null;
      apply({ ...catchUp, text: `While you were reviewing: ${catchUp.text}` });
    }
  });
}

function onSummaryBlur() {
  // After notification hash-focus, clear once the user tabs away.
  if (!politeAnnouncement.value) return;
  const version = channels.polite.version;
  queueMicrotask(() => {
    if (
      version === channels.polite.version &&
      document.activeElement?.id !== "turn-completion-summary"
    ) {
      clearChannel("polite");
    }
  });
}

onMounted(() => {
  window.addEventListener(A11Y_ANNOUNCE_EVENT, onA11yAnnouncement);
  document.addEventListener("focusin", onFocusIn);
  document.addEventListener("focusout", onFocusOut);
  politeRef.value?.addEventListener("blur", onSummaryBlur);
});
onUnmounted(() => {
  cancelTimers(channels.polite);
  cancelTimers(channels.assertive);
  window.removeEventListener(A11Y_ANNOUNCE_EVENT, onA11yAnnouncement);
  document.removeEventListener("focusin", onFocusIn);
  document.removeEventListener("focusout", onFocusOut);
  politeRef.value?.removeEventListener("blur", onSummaryBlur);
});
</script>
