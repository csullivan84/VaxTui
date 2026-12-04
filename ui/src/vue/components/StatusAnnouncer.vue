<!-- Visually hidden live region for VoiceOver / screen readers.
     Announces agent working/idle and stream connection faults without
     redesigning the visual status bar.

     Hidden from the accessibility tree when empty so Safari VO Shift+Tab
     does not land on a stale "status" artifact from an earlier turn. -->
<template>
  <div
    ref="rootRef"
    class="sr-only"
    id="turn-completion-summary"
    tabindex="-1"
    :aria-live="politeness"
    aria-atomic="true"
    :aria-hidden="announcement ? undefined : true"
    data-testid="status-announcer"
  >
    {{ announcement }}
  </div>
</template>

<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from "vue";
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
    agentWorking: boolean;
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

const rootRef = ref<HTMLElement | null>(null);
const announcement = ref("");
const politeness = ref<Politeness>("polite");
let announcementVersion = 0;
let suspended = false;
let pending: (Announcement & { hold?: boolean }) | null = null;
let held: HeldAnnouncement | null = null;
/** Clears spoken text after VO has had a chance to read it, so reverse-tab
 *  navigation does not re-encounter turn artifacts minutes later. Kept long
 *  enough for browser-notification hash focus (#turn-completion-summary). */
const CLEAR_AFTER_MS = 8000;
let clearTimer: ReturnType<typeof setTimeout> | null = null;

function clearClearTimer() {
  if (clearTimer !== null) {
    clearTimeout(clearTimer);
    clearTimer = null;
  }
}

function scheduleClear(version: number) {
  clearClearTimer();
  clearTimer = setTimeout(() => {
    clearTimer = null;
    // Do not wipe while the user is focused on the summary (notification click).
    if (document.activeElement?.id === "turn-completion-summary") return;
    if (version === announcementVersion) announcement.value = "";
  }, CLEAR_AFTER_MS);
}

function apply(announced: (Announcement & { hold?: boolean; transient?: boolean }) | null) {
  if (!announced) return;
  if (suspended) {
    // Spoken progress is stale by the time reading ends: drop it.
    if (!announced.transient) pending = announced;
    return;
  }
  // A held announcement (a goal change) is spoken ahead of the one that follows at once.
  const spoken = holdAnnouncement(held, announced, Date.now());
  held = spoken.held;
  const next = { ...announced, text: spoken.text };

  const version = ++announcementVersion;
  clearClearTimer();
  // Clear then set so repeated identical phrases still fire (VO quirk).
  announcement.value = "";
  politeness.value = next.politeness;
  if (!next.text) return;

  // Microtask is enough for the clear-then-set re-fire; no delay needed there.
  queueMicrotask(() => {
    if (version === announcementVersion) {
      announcement.value = next.text;
      scheduleClear(version);
    }
  });
}

watch(
  () => props.agentWorking,
  (working, wasWorking) => {
    // An interrupted turn did not finish successfully. Its dedicated watcher
    // speaks the recovery action, including when interruption and idle arrive together.
    if (!working && props.interrupted) return;
    // On finish, wait a tick so the parent can set tool stats before we speak.
    if (!working && wasWorking) {
      void nextTick(() => {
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
  (interrupted, previous) => apply(interruptedAnnouncement(interrupted, previous)),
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
    apply(errorAnnouncement(err, prev));
  },
);

function onA11yAnnouncement(event: Event) {
  const detail = (event as CustomEvent<A11yAnnouncementDetail>).detail;
  if (detail?.text) apply(detail);
}

// Reading the transcript holds announcements back. Live controls inside it
// (the running work strip, marked data-a11y-live) are not reading: their
// results must be heard at once.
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
  if (!announcement.value) return;
  const version = announcementVersion;
  queueMicrotask(() => {
    if (
      version === announcementVersion &&
      document.activeElement?.id !== "turn-completion-summary"
    ) {
      clearClearTimer();
      announcement.value = "";
    }
  });
}

onMounted(() => {
  window.addEventListener(A11Y_ANNOUNCE_EVENT, onA11yAnnouncement);
  document.addEventListener("focusin", onFocusIn);
  document.addEventListener("focusout", onFocusOut);
  rootRef.value?.addEventListener("blur", onSummaryBlur);
});
onUnmounted(() => {
  clearClearTimer();
  window.removeEventListener(A11Y_ANNOUNCE_EVENT, onA11yAnnouncement);
  document.removeEventListener("focusin", onFocusIn);
  document.removeEventListener("focusout", onFocusOut);
  rootRef.value?.removeEventListener("blur", onSummaryBlur);
});
</script>
