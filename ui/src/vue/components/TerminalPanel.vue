<!-- Vue port of components/TerminalPanel.tsx. A bottom dock of ephemeral
     terminals backed by server-side dtach sessions (so they survive
     conversation switches + reloads). Preserves the .terminal-panel* class
     contract, the action-button titles, and the tab status indicators.

     The EphemeralTerminal type is re-exported here (from terminalTypes.ts) so
     other code can `import type { EphemeralTerminal } from
     "./components/TerminalPanel.vue"` exactly as it imported from the React
     module. The actual xterm.js + websocket lifecycle lives in the
     TerminalInstance.vue child (one per terminal).

     React callback props are mapped to emits:
       onClose                -> emit("close", id)
       onInsertIntoInput      -> emit("insert-into-input", text)
       onAutoFocusConsumed    -> emit("auto-focus-consumed")
       onActiveTerminalExited -> emit("active-terminal-exited")
       onAttached             -> emit("attached", id, termId, closeOnExit)
     The presence of an onInsertIntoInput handler in React (which gates the
     insert buttons) is mirrored by the required `canInsertIntoInput` prop. -->
<template>
  <div
    v-show="visible.length > 0"
    ref="panelRef"
    :class="`terminal-panel${minimized ? ' terminal-panel-minimized' : ''}`"
    :style="minimized ? undefined : { height: `${height}px`, flexShrink: 0 }"
  >
    <!-- Resize handle at top — hidden when minimized -->
    <div
      v-if="!minimized"
      class="terminal-panel-resize-handle"
      @pointerdown="startResize"
      @pointermove="resize"
      @pointerup="stopResize"
      @pointercancel="stopResize"
      @lostpointercapture="stopResize"
    >
      <div class="terminal-panel-resize-grip" />
    </div>

    <!-- Tab bar + actions -->
    <div class="terminal-panel-header">
      <!-- Minimize/maximize toggle -->
      <button
        v-tooltip.top="minimized ? 'Expand terminals' : 'Minimize terminals'"
        class="terminal-panel-action-btn"
        :aria-label="minimized ? 'Expand terminals' : 'Minimize terminals'"
        @click="toggleMinimized"
      >
        <ChevronUpIcon v-if="minimized" />
        <ChevronDownIcon v-else />
      </button>

      <div
        class="terminal-panel-tabs"
        role="tablist"
        aria-label="Terminal sessions. Control+Shift+] next, Control+Shift+[ previous, Control+Shift+W close."
      >
        <template v-for="(t, idx) in visible" :key="t.id">
          <!-- Separator between global terminals and the ones pinned to this
               conversation. -->
          <div
            v-if="idx > 0 && t.conversationId !== null && visible[idx - 1].conversationId === null"
            class="terminal-panel-tabs-divider"
          />
          <div
            :ref="(el) => setTabRef(t.id, el)"
            role="tab"
            :tabindex="t.id === activeTabId ? 0 : -1"
            :aria-selected="t.id === activeTabId"
            :aria-label="`Terminal ${idx + 1}: ${tabLabel(t.command)}`"
            :class="`terminal-panel-tab${t.id === activeTabId ? ' terminal-panel-tab-active' : ''}`"
            :title="t.command"
            @click="onTabClick(t.id)"
            @keydown="onTabKeydown($event, t.id, idx)"
          >
            <span
              v-if="isAlive(t.id) && t.conversationId !== null"
              class="terminal-panel-tab-pin-badge"
              aria-hidden="true"
            >
              <PinIcon />
            </span>
            <span
              v-if="statusMap.get(t.id)?.status === 'running'"
              class="terminal-panel-tab-indicator terminal-panel-tab-running"
              >●</span
            >
            <span
              v-if="statusMap.get(t.id)?.status === 'exited' && statusMap.get(t.id)?.exitCode === 0"
              class="terminal-panel-tab-indicator terminal-panel-tab-success"
              >✓</span
            >
            <span
              v-if="statusMap.get(t.id)?.status === 'exited' && statusMap.get(t.id)?.exitCode !== 0"
              class="terminal-panel-tab-indicator terminal-panel-tab-error"
              >✗</span
            >
            <span
              v-if="statusMap.get(t.id)?.status === 'error'"
              class="terminal-panel-tab-indicator terminal-panel-tab-error"
              >✗</span
            >
            <span class="terminal-panel-tab-label">{{ tabLabel(t.command) }}</span>
            <button
              v-tooltip.top="'Close terminal'"
              class="terminal-panel-tab-close"
              :aria-label="`Close terminal ${idx + 1}`"
              tabindex="-1"
              @click.stop="emit('close', t.id)"
            >
              ×
            </button>
          </div>
        </template>
      </div>

      <!-- Action buttons — hidden when minimized -->
      <div v-if="!minimized" class="terminal-panel-actions">
        <!-- Active terminal scope toggle: keyboard-reachable outside role="tab".
             Hidden once the terminal has exited or errored. The tooltip lives
             on a wrapper because a disabled button does not emit hover events. -->
        <span
          v-if="activeTerminal && isAlive(activeTerminal.id)"
          v-tooltip.top="scopeTooltip(activeTerminal)"
          class="terminal-panel-tab-scope"
        >
          <button
            type="button"
            :class="`terminal-panel-tab-pin terminal-panel-action-btn${activeTerminal.conversationId !== null ? ' terminal-panel-tab-pin-pinned' : ''}`"
            :disabled="scopeDisabled(activeTerminal)"
            :aria-label="scopeTooltip(activeTerminal)"
            :aria-pressed="activeTerminal.conversationId !== null"
            @click="toggleScope(activeTerminal)"
          >
            <PinIcon />
          </button>
        </span>
        <button
          type="button"
          v-tooltip.top="'Copy visible screen'"
          :class="`terminal-panel-action-btn${copyFeedback === 'copyScreen' ? ' terminal-panel-action-btn-feedback' : ''}`"
          aria-label="Copy visible screen"
          @click="copyScreen"
        >
          <CheckIcon v-if="copyFeedback === 'copyScreen'" />
          <CopyIcon v-else />
        </button>
        <button
          v-tooltip.top="
            'Copy all output (clipboard; enable Screen reader mode to arrow-read the buffer)'
          "
          :class="`terminal-panel-action-btn${copyFeedback === 'copyAll' ? ' terminal-panel-action-btn-feedback' : ''}`"
          aria-label="Copy all terminal output to clipboard"
          @click="copyAll"
        >
          <CheckIcon v-if="copyFeedback === 'copyAll'" />
          <CopyAllIcon v-else />
        </button>
        <template v-if="canInsertIntoInput">
          <button
            v-tooltip.top="'Insert visible screen into input'"
            :class="`terminal-panel-action-btn${copyFeedback === 'insertScreen' ? ' terminal-panel-action-btn-feedback' : ''}`"
            aria-label="Insert visible screen into input"
            @click="insertScreen"
          >
            <CheckIcon v-if="copyFeedback === 'insertScreen'" />
            <InsertIcon v-else />
          </button>
          <button
            v-tooltip.top="'Insert all output into input'"
            :class="`terminal-panel-action-btn${copyFeedback === 'insertAll' ? ' terminal-panel-action-btn-feedback' : ''}`"
            aria-label="Insert all output into input"
            @click="insertAll"
          >
            <CheckIcon v-if="copyFeedback === 'insertAll'" />
            <InsertAllIcon v-else />
          </button>
        </template>
        <div class="terminal-panel-actions-divider" />
        <button
          ref="historyTriggerRef"
          type="button"
          v-tooltip.top="'Command history'"
          class="terminal-panel-action-btn"
          aria-label="Command history"
          aria-haspopup="dialog"
          :aria-expanded="historyOpen"
          @click="toggleHistory"
        >
          H
        </button>
        <button
          type="button"
          v-tooltip.top="'Close active terminal'"
          class="terminal-panel-action-btn"
          aria-label="Close active terminal"
          @click="handleCloseActive"
        >
          <CloseIcon />
        </button>
      </div>
    </div>

    <div
      v-if="historyOpen && !minimized"
      ref="historyDialogRef"
      class="terminal-panel-history"
      role="dialog"
      aria-label="Terminal command history"
      @keydown="onHistoryKeydown"
    >
      <div class="terminal-panel-history-header">
        <span>Recent commands</span>
        <button
          ref="historyCloseBtnRef"
          type="button"
          class="terminal-panel-action-btn"
          aria-label="Close history"
          @click="closeHistory(true)"
        >
          ×
        </button>
      </div>
      <ul class="terminal-panel-history-list">
        <li v-if="commandHistory.length === 0" class="terminal-panel-history-empty">
          No history yet.
        </li>
        <li v-for="(cmd, i) in commandHistory" :key="i">
          <button
            type="button"
            class="terminal-panel-history-item"
            @click="insertHistoryCommand(cmd)"
          >
            {{ cmd }}
          </button>
        </li>
      </ul>
    </div>

    <!-- A failed pin change stays on screen until the next press; App speaks
         it once (announceA11y), so this line is not a live region. -->
    <p v-if="scopeError" class="terminal-panel-scope-error">{{ scopeError }}</p>

    <!-- Terminal content area — hidden (not unmounted) when minimized -->
    <div class="terminal-panel-content" :style="minimized ? { display: 'none' } : undefined">
      <TerminalInstance
        v-for="t in terminals"
        :key="t.id"
        :term="t"
        :is-visible="!minimized && t.id === activeTabId"
        :is-dark="isDark"
        :conversation-id="conversationId ?? null"
        :workspace-id="workspaceId ?? null"
        :model="t.model || model || null"
        @status-change="handleStatusChange"
        @register="registerXterm"
        @unregister="unregisterXterm"
        @attached="handleAttached"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { responseDetail } from "../../services/responseDetail";
import {
  computed,
  nextTick,
  onMounted,
  onUnmounted,
  ref,
  watch,
  type ComponentPublicInstance,
} from "vue";
import type { Terminal } from "@xterm/xterm";
import { useDarkMode } from "../../services/theme";
import TerminalInstance from "./TerminalInstance.vue";
import type { TermStatus } from "./terminalHelpers";
import { nextActiveTab, visibleTerminals } from "./terminalHelpers";
import type { EphemeralTerminal } from "./terminalTypes";
import CopyIcon from "./terminalIcons/CopyIcon.vue";
import CopyAllIcon from "./terminalIcons/CopyAllIcon.vue";
import InsertIcon from "./terminalIcons/InsertIcon.vue";
import InsertAllIcon from "./terminalIcons/InsertAllIcon.vue";
import CheckIcon from "./terminalIcons/CheckIcon.vue";
import CloseIcon from "./terminalIcons/CloseIcon.vue";
import ChevronUpIcon from "./terminalIcons/ChevronUpIcon.vue";
import ChevronDownIcon from "./terminalIcons/ChevronDownIcon.vue";
import { announceA11y } from "../../services/a11yAnnouncer";
import { isMac } from "../../utils/menuShortcuts";
import PinIcon from "./terminalIcons/PinIcon.vue";

// Re-export EphemeralTerminal so importers can keep importing it from this
// module (the canonical definition lives in terminalTypes.ts).
export type { EphemeralTerminal } from "./terminalTypes";

const props = defineProps<{
  terminals: EphemeralTerminal[];
  autoFocusId?: string | null;
  // When false, the workbench is hidden and chords must not act on it.
  active?: boolean;
  // Mirrors the presence of React's onInsertIntoInput callback, which gates
  // the insert buttons. When false the insert actions are not rendered.
  canInsertIntoInput?: boolean;
  // Context surfaced to spawned sessions via SHELLEY_* env vars. Only used on
  // initial spawn; reattaches use the env baked in when the session was
  // created.
  conversationId?: string | null;
  workspaceId?: string | null;
  model?: string | null;
}>();

const emit = defineEmits<{
  (e: "close", id: string): void;
  (e: "insert-into-input", text: string): void;
  (e: "auto-focus-consumed"): void;
  (e: "active-terminal-exited"): void;
  // termId is null for a terminal without a persistent session.
  (e: "attached", id: string, termId: string | null, closeOnExit: boolean): void;
  // scope-change: terminal id, new owner (null for global). Emitted only after
  // the server has accepted the change, or at once for an unpersisted terminal.
  (e: "scope-change", id: string, conversationId: string | null): void;
  (e: "scope-error", message: string): void;
}>();

const activeTabId = ref<string | null>(null);
const height = ref(300);
const minimized = ref(false);
const copyFeedback = ref<string | null>(null);
const panelRef = ref<HTMLDivElement | null>(null);
const statusMap = ref<Map<string, { status: TermStatus; exitCode: number | null }>>(new Map());
// Terminals to offer as tabs here: this conversation's own, then the global
// ones. Every terminal stays mounted regardless; this only drives what is
// reachable from the tab bar.
const visible = computed(() => visibleTerminals(props.terminals, props.conversationId ?? null));
const activeTerminal = computed(() => visible.value.find((t) => t.id === activeTabId.value) ?? null);
const tabRefs = new Map<string, HTMLElement>();
const historyTriggerRef = ref<HTMLButtonElement | null>(null);
const historyDialogRef = ref<HTMLDivElement | null>(null);
const historyCloseBtnRef = ref<HTMLButtonElement | null>(null);

function setTabRef(id: string, el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLElement) tabRefs.set(id, el);
  else tabRefs.delete(id);
}

// Terminal ids with a scope request in flight, so a pin cannot be
// double-submitted while its previous request is pending.
const scopePending = ref<Set<string>>(new Set());
const scopeError = ref<string | null>(null);

function failScope(message: string) {
  scopeError.value = message;
  emit("scope-error", message);
}

// A terminal is alive if the server hasn't reported it as exited or errored.
// Dead terminals have no server-side record to scope against.
function isAlive(id: string): boolean {
  const s = statusMap.value.get(id)?.status;
  return s !== "exited" && s !== "error";
}

// The global -> local direction needs a conversation to pin the terminal to,
// which /new does not have. A dead terminal can't be scoped at all, nor one
// whose server session has not answered yet (it shows running from the
// socket's open, before the session id arrives).
function scopeDisabled(t: EphemeralTerminal): boolean {
  if (scopePending.value.has(t.id) || !isAlive(t.id)) return true;
  if (!t.termId && !t.unpersisted) return true;
  return t.conversationId === null && !props.conversationId;
}

function scopeTooltip(t: EphemeralTerminal): string {
  if (t.conversationId === null) {
    if (!props.conversationId) return "Open a conversation to pin this terminal";
    return "Pin to this conversation";
  }
  return "Unpin to show in all conversations";
}

async function toggleScope(t: EphemeralTerminal) {
  if (scopeDisabled(t)) return;
  scopeError.value = null;
  const next = t.conversationId === null ? (props.conversationId ?? null) : null;
  // An unpersisted terminal's scope exists only in this page.
  if (t.unpersisted) {
    emit("scope-change", t.id, next);
    return;
  }
  const termId = t.termId;
  if (!termId) return; // scopeDisabled: no server session yet
  scopePending.value = new Set(scopePending.value).add(t.id);
  try {
    const res = await fetch(`/api/terminals/${encodeURIComponent(termId)}/scope`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ conversation_id: next }),
    });
    if (!res.ok) {
      throw new Error(await responseDetail(res));
    }
    emit("scope-change", t.id, next);
  } catch (err) {
    failScope(err instanceof Error ? err.message : "Failed to change terminal scope");
  } finally {
    const cleared = new Set(scopePending.value);
    cleared.delete(t.id);
    scopePending.value = cleared;
  }
}

let resizeDrag: { pointerId: number; y: number; height: number } | null = null;
const historyOpen = ref(false);
const HISTORY_KEY = "shelley-terminal-command-history";
const commandHistory = ref<string[]>(loadHistory());

function loadHistory(): string[] {
  try {
    const raw = JSON.parse(localStorage.getItem(HISTORY_KEY) || "[]");
    return Array.isArray(raw)
      ? raw.filter((x): x is string => typeof x === "string").slice(0, 40)
      : [];
  } catch {
    return [];
  }
}

function pushHistory(command: string) {
  const cmd = command.trim();
  if (!cmd) return;
  const next = [cmd, ...commandHistory.value.filter((c) => c !== cmd)].slice(0, 40);
  commandHistory.value = next;
  try {
    localStorage.setItem(HISTORY_KEY, JSON.stringify(next));
  } catch {
    /* ignore */
  }
}

function openHistory() {
  historyOpen.value = true;
  void nextTick(() => {
    const firstItem = historyDialogRef.value?.querySelector<HTMLButtonElement>(
      ".terminal-panel-history-item",
    );
    (firstItem ?? historyCloseBtnRef.value)?.focus();
  });
}

function closeHistory(restoreFocus = true) {
  historyOpen.value = false;
  if (restoreFocus) {
    void nextTick(() => historyTriggerRef.value?.focus());
  }
}

function toggleHistory() {
  if (historyOpen.value) closeHistory(true);
  else openHistory();
}

function onHistoryKeydown(e: KeyboardEvent) {
  if (e.key === "Escape") {
    e.preventDefault();
    e.stopPropagation();
    closeHistory(true);
  }
}

function insertHistoryCommand(cmd: string) {
  if (!props.canInsertIntoInput) {
    announceA11y("Cannot insert command: composer insert is unavailable.");
    return;
  }
  emit("insert-into-input", cmd);
  closeHistory(true);
  announceA11y(`Inserted command into input: ${cmd}`);
}

const isDark = useDarkMode();
onMounted(() => {
  window.addEventListener("keydown", onPanelShortcut, true);
});
onUnmounted(() => {
  window.removeEventListener("keydown", onPanelShortcut, true);
});

// Re-resolve the selected tab whenever the visible set can have changed: the
// app-wide terminal collection changed, a terminal was re-scoped, or the user
// switched conversations. Keyed on ids (plus scope) rather than counts, since
// two conversations can hold the same number of different terminals.
//
// knownIds is every terminal id the panel has seen in the app-wide collection.
// Anything absent from it is brand new — just opened, or restored from the
// server on load — and takes the selection. A terminal that merely became
// visible because the user switched conversations is already known, so it
// leaves the selection alone: that is what keeps a selected global terminal
// selected across conversation switches.
let knownIds = new Set<string>();
watch(
  () =>
    [
      props.terminals.map((t) => `${t.id}:${t.conversationId ?? ""}`).join("\u0000"),
      props.conversationId ?? "",
    ] as const,
  () => {
    const created = props.terminals.map((t) => t.id).filter((id) => !knownIds.has(id));
    knownIds = new Set(props.terminals.map((t) => t.id));
    const next = nextActiveTab(
      visible.value.map((t) => t.id),
      created,
      activeTabId.value,
    );
    activeTabId.value = next.id;
    if (next.created) {
      minimized.value = false; // expand when a new terminal arrives
      const createdTerm = props.terminals.find((t) => t.id === next.id);
      if (createdTerm) {
        pushHistory(createdTerm.command);
        announceA11y(`Terminal opened for ${createdTerm.command}.`);
      }
    }
  },
  { immediate: true },
);

function handleStatusChange(id: string, status: TermStatus, exitCode: number | null) {
  const prev = statusMap.value;
  const next = new Map(prev);
  const existing = next.get(id);
  // Don't overwrite exit status with ws.onclose
  if (existing && existing.status === "exited" && status === "exited") {
    return;
  }
  next.set(id, {
    status,
    exitCode: exitCode ?? existing?.exitCode ?? null,
  });
  statusMap.value = next;
  const terminal = props.terminals.find((item) => item.id === id);
  const command = terminal?.command || "terminal session";
  if (status === "running" && existing?.status !== "running") {
    announceA11y(`${terminal?.termId ? "Terminal attached" : "Terminal connected"}: ${command}.`);
  } else if (status === "exited" && existing?.status !== "exited") {
    announceA11y(
      exitCode === null
        ? `Terminal disconnected: ${command}.`
        : `Terminal exited with code ${exitCode}: ${command}.`,
      exitCode && exitCode !== 0 ? "assertive" : "polite",
    );
  } else if (status === "error" && existing?.status !== "error") {
    announceA11y(`Terminal error: ${command}.`, "assertive");
  }
  if (status === "exited" && exitCode !== null && terminal?.closeOnExit) {
    const hadFocus = !!panelRef.value?.contains(document.activeElement);
    // Let the exit watcher restore chat focus before removing the active tab.
    void nextTick(() => {
      emit("close", id);
      if (hadFocus) restoreFocusAfterAutoClose();
    });
  }
}

// An auto-closed terminal that held focus must not leave it on <body>. The
// exit watcher's composer focus runs first (it waits a task too); when the
// composer is hidden, as in the Workbench pane, land on the terminal now
// active, else on the tab that names this pane.
function restoreFocusAfterAutoClose() {
  setTimeout(() => {
    const focused = document.activeElement;
    if (focused && focused !== document.body) return;
    const next = activeTabId.value ? xtermRegistry.get(activeTabId.value) : undefined;
    if (next) {
      next.focus();
      return;
    }
    const pane = panelRef.value?.closest<HTMLElement>('[role="tabpanel"]');
    const tab = pane?.getAttribute("aria-labelledby");
    if (tab) document.getElementById(tab)?.focus();
  }, 0);
}

// termId is null for a terminal without a persistent session; TerminalInstance
// announces that case itself.
function handleAttached(id: string, termId: string | null, closeOnExit: boolean) {
  emit("attached", id, termId, closeOnExit);
  if (termId === null) return;
  const terminal = props.terminals.find((item) => item.id === id);
  announceA11y(`Terminal session attached: ${terminal?.command || termId}.`);
}

// Pointer capture keeps mouse, touch, and pen drags on the handle.
function startResize(e: PointerEvent) {
  if (!e.isPrimary || e.button !== 0) return;
  e.preventDefault();
  const handle = e.currentTarget as HTMLElement;
  // A resize must not revive a dismissed soft keyboard.
  const active = handle.ownerDocument.activeElement;
  if (e.pointerType === "touch" && active instanceof HTMLElement) active.blur();
  resizeDrag = {
    pointerId: e.pointerId,
    y: e.clientY,
    height: handle.parentElement!.getBoundingClientRect().height,
  };
  handle.setPointerCapture(e.pointerId);
}

function resize(e: PointerEvent) {
  if (resizeDrag?.pointerId !== e.pointerId) return;
  height.value = Math.max(80, Math.min(800, resizeDrag.height + resizeDrag.y - e.clientY));
}

function stopResize(e: PointerEvent) {
  if (resizeDrag?.pointerId === e.pointerId) resizeDrag = null;
}

function showFeedback(type: string) {
  copyFeedback.value = type;
  setTimeout(() => (copyFeedback.value = null), 1500);
}

// Registry of xterm instances and fit callbacks by terminal id.
const xtermRegistry = new Map<string, Terminal>();
const fitRegistry = new Map<string, () => void>();
function registerXterm(id: string, xterm: Terminal, fit: () => void) {
  xtermRegistry.set(id, xterm);
  fitRegistry.set(id, fit);
}
function unregisterXterm(id: string) {
  xtermRegistry.delete(id);
  fitRegistry.delete(id);
}

// Auto-focus terminal when autoFocusId is set (React effect on
// [autoFocusId, onAutoFocusConsumed]).
watch(
  () => props.autoFocusId,
  (autoFocusId) => {
    if (!autoFocusId) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    let attempt = 0;
    const tryFocus = () => {
      if (cancelled) return;
      const xterm = xtermRegistry.get(autoFocusId);
      if (xterm) {
        activeTabId.value = autoFocusId;
        minimized.value = false; // expand when focusing a terminal
        // Double-rAF to ensure we're past any keyup/form events that might steal focus
        requestAnimationFrame(() => {
          requestAnimationFrame(() => {
            xterm.focus();
          });
        });
        emit("auto-focus-consumed");
        return;
      }
      if (++attempt < 10) {
        timer = setTimeout(tryFocus, 50);
      }
    };
    // Small initial delay to let the form submit / keyup events settle
    timer = setTimeout(tryFocus, 50);
    // Cleanup when autoFocusId changes again.
    const stop = watch(
      () => props.autoFocusId,
      () => {
        cancelled = true;
        clearTimeout(timer);
        stop();
      },
    );
  },
);

// Restore focus to message input when the active terminal exits (React effect
// on [activeTabId, statusMap, onActiveTerminalExited]).
const prevActiveStatusRef = {
  current: { tabId: null as string | null, status: undefined as TermStatus | undefined },
};
watch(
  () => [activeTabId.value, statusMap.value] as const,
  () => {
    if (!activeTabId.value) return;
    const info = statusMap.value.get(activeTabId.value);
    const prev = prevActiveStatusRef.current;
    // Only trigger on status transition within the same tab
    const wasRunning = prev.tabId === activeTabId.value && prev.status === "running";
    prevActiveStatusRef.current = { tabId: activeTabId.value, status: info?.status };
    if (wasRunning && (info?.status === "exited" || info?.status === "error")) {
      emit("active-terminal-exited");
    }
  },
);

function getBufferText(mode: "screen" | "all"): string {
  if (!activeTabId.value) return "";
  const xterm = xtermRegistry.get(activeTabId.value);
  if (!xterm) return "";

  const lines: string[] = [];
  const buffer = xterm.buffer.active;

  if (mode === "screen") {
    const startRow = buffer.viewportY;
    for (let i = 0; i < xterm.rows; i++) {
      const line = buffer.getLine(startRow + i);
      if (line) lines.push(line.translateToString(true));
    }
  } else {
    for (let i = 0; i < buffer.length; i++) {
      const line = buffer.getLine(i);
      if (line) lines.push(line.translateToString(true));
    }
  }
  return lines.join("\n").trimEnd();
}

function copyScreen() {
  const text = getBufferText("screen");
  void navigator.clipboard.writeText(text);
  showFeedback("copyScreen");
  const n = text ? text.split("\n").length : 0;
  announceA11y(
    n
      ? `Copied ${n} visible line${n === 1 ? "" : "s"} to clipboard.`
      : "Nothing to copy from the visible screen.",
  );
}
function copyAll() {
  const text = getBufferText("all");
  void navigator.clipboard.writeText(text);
  showFeedback("copyAll");
  const n = text ? text.split("\n").length : 0;
  // Clipboard is not navigable with VO left/right; announce so the action is audible.
  announceA11y(
    n
      ? `Copied ${n} line${n === 1 ? "" : "s"} of terminal output to clipboard. Paste elsewhere to read, or use Screen reader mode and arrow through the terminal rows.`
      : "Nothing to copy from the terminal.",
  );
}
function insertScreen() {
  if (props.canInsertIntoInput) {
    const text = getBufferText("screen");
    emit("insert-into-input", text);
    showFeedback("insertScreen");
    const n = text ? text.split("\n").length : 0;
    announceA11y(n ? `Inserted ${n} visible lines into the message input.` : "Nothing to insert.");
  }
}
function insertAll() {
  if (props.canInsertIntoInput) {
    const text = getBufferText("all");
    emit("insert-into-input", text);
    showFeedback("insertAll");
    const n = text ? text.split("\n").length : 0;
    announceA11y(n ? `Inserted ${n} lines into the message input.` : "Nothing to insert.");
  }
}

function handleCloseActive() {
  if (!activeTabId.value) return;
  const id = activeTabId.value;
  const label = tabLabel(props.terminals.find((t) => t.id === id)?.command || "terminal");
  emit("close", id);
  announceA11y(`Closed terminal: ${label}.`);
}

function toggleMinimized() {
  minimized.value = !minimized.value;
  if (minimized.value) historyOpen.value = false;
  announceA11y(minimized.value ? "Terminals minimized." : "Terminals expanded.");
}

defineExpose({ getSelectedTerminalId: () => activeTabId.value });

function onTabClick(id: string) {
  selectTerminal(id, { focus: "xterm" });
}

function selectTerminal(
  id: string,
  options: { announce?: boolean; focus?: "xterm" | "tab" | "none" } = {},
) {
  const { announce = true, focus = "xterm" } = options;
  activeTabId.value = id;
  if (minimized.value) minimized.value = false;
  const tabs = visible.value;
  const term = tabs.find((t) => t.id === id);
  const idx = tabs.findIndex((t) => t.id === id);
  if (announce && term) {
    announceA11y(`Terminal ${idx + 1} of ${tabs.length}: ${tabLabel(term.command)}.`);
  }
  if (focus === "tab") {
    void nextTick(() => tabRefs.get(id)?.focus());
  } else if (focus === "xterm") {
    // Focus the shell after the tab is shown.
    requestAnimationFrame(() => {
      xtermRegistry.get(id)?.focus();
    });
  }
}

function switchTerminal(delta: number, focus: "xterm" | "tab" = "xterm") {
  const tabs = visible.value;
  if (tabs.length === 0) return;
  const cur = tabs.findIndex((t) => t.id === activeTabId.value);
  const base = cur < 0 ? 0 : cur;
  const next = (base + delta + tabs.length) % tabs.length;
  selectTerminal(tabs[next].id, { focus });
}

function onTabKeydown(e: KeyboardEvent, id: string, idx: number) {
  const tabs = visible.value;
  if (e.key === "ArrowRight" || e.key === "ArrowDown") {
    e.preventDefault();
    switchTerminal(1, "tab");
    return;
  }
  if (e.key === "ArrowLeft" || e.key === "ArrowUp") {
    e.preventDefault();
    switchTerminal(-1, "tab");
    return;
  }
  if (e.key === "Home") {
    e.preventDefault();
    if (tabs.length > 0) selectTerminal(tabs[0].id, { focus: "tab" });
    return;
  }
  if (e.key === "End") {
    e.preventDefault();
    if (tabs.length > 0) selectTerminal(tabs[tabs.length - 1].id, { focus: "tab" });
    return;
  }
  if (e.key === "Delete" || e.key === "Backspace") {
    e.preventDefault();
    emit("close", id);
    announceA11y(`Closed terminal ${idx + 1}.`);
    return;
  }
  if (e.key === "Enter" || e.key === " ") {
    e.preventDefault();
    selectTerminal(id, { focus: "xterm" });
  }
}

const TERMINAL_MINIMIZE_CODE = isMac ? "KeyM" : "Backquote";

// Global chords while any terminal exists. Shift+Ctrl avoids clobbering shell
// readline (Ctrl+W = kill-word, Ctrl+[ = esc, etc.).
function onPanelShortcut(e: KeyboardEvent) {
  if (props.active === false) return;
  const tabs = visible.value;
  if (tabs.length === 0) return;
  if (e.type !== "keydown") return;
  // Literal Control+Shift only: Cmd+Shift chords belong to the browser and the
  // app menu (e.g. Cmd+Shift+M records audio on Mac).
  if (!e.shiftKey || !e.ctrlKey || e.metaKey || e.altKey) return;

  const key = e.key;
  // Next / previous tab
  if (key === "]" || key === "}") {
    e.preventDefault();
    e.stopPropagation();
    switchTerminal(1);
    return;
  }
  if (key === "[" || key === "{") {
    e.preventDefault();
    e.stopPropagation();
    switchTerminal(-1);
    return;
  }
  // Close active
  if (key === "w" || key === "W") {
    e.preventDefault();
    e.stopPropagation();
    handleCloseActive();
    return;
  }
  // Minimize / expand. Off-Mac, Ctrl+Shift+M records audio, so use Ctrl+Shift+`.
  if (e.code === TERMINAL_MINIMIZE_CODE) {
    e.preventDefault();
    e.stopPropagation();
    toggleMinimized();
    return;
  }
  // Jump to terminal 1–9. Shift turns the key into "!", "@", …, so match the
  // physical key.
  const digit = /^Digit([1-9])$/.exec(e.code);
  if (digit) {
    const n = Number(digit[1]) - 1;
    if (n < tabs.length) {
      e.preventDefault();
      e.stopPropagation();
      selectTerminal(tabs[n].id);
    }
  }
}

// Refit the active terminal once un-minimizing has updated the DOM.
const wasMinimizedRef = { current: minimized.value };
watch(
  () => [minimized.value, activeTabId.value] as const,
  () => {
    const wasMinimized = wasMinimizedRef.current;
    wasMinimizedRef.current = minimized.value;
    const id = activeTabId.value;
    if (wasMinimized && !minimized.value && id) {
      void nextTick(() => {
        if (!minimized.value && activeTabId.value === id) {
          fitRegistry.get(id)?.();
        }
      });
    }
  },
);

// Truncate command for tab label
function tabLabel(cmd: string): string {
  // Show first word or first 30 chars
  const firstWord = cmd.split(/\s+/)[0];
  if (firstWord.length > 30) return firstWord.substring(0, 27) + "...";
  return firstWord;
}
</script>

<style scoped>
.terminal-panel-tab-pin-badge {
  display: inline-flex;
  align-items: center;
  color: var(--primary);
  flex-shrink: 0;
}

.terminal-panel-tab-pin-badge :deep(svg) {
  width: 11px;
  height: 11px;
  fill: currentColor;
  fill-opacity: 0.3;
}

.terminal-panel-actions .terminal-panel-tab-pin {
  width: 24px;
  height: 24px;
  margin: 0;
}

.terminal-panel-actions .terminal-panel-tab-pin::before {
  display: none;
}

.terminal-panel-actions .terminal-panel-tab-pin-pinned {
  color: var(--primary);
}
</style>
