<!-- Vue port of the TerminalInstanceWithRegistry inner component of
     components/TerminalPanel.tsx. Owns a single xterm.js instance + its
     dtach-backed websocket. The Terminal is created imperatively in
     onMounted on the container template ref and disposed in onUnmounted
     (mirrors the React effect + cleanup). The xterm instance is surfaced to
     the parent via the "register"/"unregister" emits (the React
     onRegister/onUnregister callbacks).

     shelley-a11y: a plain-text buffer mirror sits beside xterm so VO can
     arrow/Tab through full command output (ls, etc.). xterm's live region
     only announces short bursts and traps Tab in the helper textarea. -->
<template>
  <div
    class="terminal-instance"
    :data-terminal-id="term.id"
    :style="{
      display: isVisible ? 'flex' : 'none',
      backgroundColor: isDark ? '#1a1b26' : '#f8f9fa',
    }"
  >
    <div
      v-if="disconnected"
      class="terminal-instance-reconnect-bar"
      role="status"
      aria-live="polite"
    >
      <span>{{
        reconnecting ? "Terminal disconnected. Reconnecting…" : "Terminal disconnected."
      }}</span>
      <button type="button" class="terminal-instance-reconnect-btn" @click="reconnectNow">
        Reconnect
      </button>
    </div>
    <div ref="containerRef" class="terminal-instance-xterm" aria-label="Terminal shell input" />
    <!-- Plain text mirror of the buffer: navigable with VO left/right and Tab. -->
    <pre
      ref="outputLogRef"
      class="terminal-instance-a11y-log"
      tabindex="0"
      role="log"
      aria-live="off"
      aria-atomic="false"
      aria-label="Terminal output (read-only). Tab returns to shell input; Escape leaves the terminal."
      @focus="onOutputLogFocus"
      @keydown="onOutputLogKeydown"
      >{{ bufferText || "(no output yet)" }}</pre>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from "vue";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { WebglAddon } from "@xterm/addon-webgl";
import type { EphemeralTerminal } from "./terminalTypes";
import {
  getTerminalTheme,
  base64ToUint8Array,
  recordTerminalLiveOutput,
  shouldPauseTerminalLiveOutput,
  TERMINAL_LIVE_OUTPUT_LIMIT_MS,
  type TerminalLiveOutputWindow,
  type TermStatus,
} from "./terminalHelpers";
import { announceA11y } from "../../services/a11yAnnouncer";
import { splitInput } from "./terminalInput";

const props = defineProps<{
  term: EphemeralTerminal;
  isVisible: boolean;
  isDark: boolean;
  conversationId?: string | null;
  workspaceId?: string | null;
  model?: string | null;
}>();

const emit = defineEmits<{
  // status-change: id, status, exitCode (React onStatusChange)
  (e: "status-change", id: string, status: TermStatus, exitCode: number | null): void;
  // register/unregister: id, xterm instance, and its fit callback
  (e: "register", id: string, xterm: Terminal, fit: () => void): void;
  (e: "unregister", id: string): void;
  // attached: id, termId (null without a persistent session), exit policy
  (e: "attached", id: string, termId: string | null, closeOnExit: boolean): void;
  // escape: fired when the user presses Escape to leave the terminal
  (e: "escape"): void;
}>();

const containerRef = ref<HTMLDivElement | null>(null);
const outputLogRef = ref<HTMLPreElement | null>(null);
const bufferText = ref("");
const disconnected = ref(false);
const reconnecting = ref(false);
let xtermInst: Terminal | null = null;
const FONT_FAMILY = 'Consolas, "Liberation Mono", Menlo, Courier, monospace';
const ICON_FONT = '"Symbols Nerd Font Mono"'; // see src/styles.css
const MAX_AUTO_RECONNECT_ATTEMPTS = 8;
let fitAddon: FitAddon | null = null;
let webglAddon: WebglAddon | null = null;
let webglUnavailable = false;
let ws: WebSocket | null = null;
let ro: ResizeObserver | null = null;
let handlePointerDown: ((e: PointerEvent) => void) | null = null;
let handleShellFocus: (() => void) | null = null;
let handleShellBlur: (() => void) | null = null;
let mirrorTimer: ReturnType<typeof setTimeout> | null = null;
let liveOutputTimer: ReturnType<typeof setTimeout> | null = null;
let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
let reconnectAttempt = 0;
let liveOutputWindow: TerminalLiveOutputWindow | null = null;
let liveOutputPaused = true;
let liveOutputCapped = false;
let currentTermId: string | null = props.term.termId ?? null;
let unmounted = false;
// settled is set once the server reported a definitive outcome (exit or
// error) for this session, so a later socket close is not mistaken for one.
let settled = false;

function liveOutputPauseSeconds() {
  return TERMINAL_LIVE_OUTPUT_LIMIT_MS / 1000;
}

function stopTerminalLiveOutput(announce: boolean) {
  if (!xtermInst) return;
  liveOutputPaused = true;
  if (liveOutputTimer) clearTimeout(liveOutputTimer);
  liveOutputTimer = null;
  liveOutputWindow = null;
  // Disposing xterm's accessibility manager prevents it from accumulating a
  // huge silent live-region value that would all be read when resumed. The
  // separate output log remains available for manual review.
  xtermInst.options.screenReaderMode = false;
  if (announce) {
    liveOutputCapped = true;
    announceA11y(
      `Terminal live output paused after ${liveOutputPauseSeconds()} seconds. Press Escape to resume, or Tab to Terminal output to read.`,
    );
  }
}

// The WebGL renderer draws box-drawing, block and powerline characters itself,
// filling the cell, so powerline status bars join up seamlessly; the DOM
// renderer can only use the font's glyphs. Without WebGL2 the terminal stays
// on the DOM renderer. It is attached only while visible so hidden terminals
// across conversations do not exhaust browser WebGL contexts.
function attachWebgl(xterm: Terminal) {
  if (webglAddon || webglUnavailable || !props.isVisible) return;
  try {
    const webgl = new WebglAddon();
    webglAddon = webgl;
    webgl.onContextLoss(() => {
      if (webglAddon === webgl) webglAddon = null;
      webgl.dispose();
      fitAndNotifyServer();
    });
    xterm.loadAddon(webgl);
  } catch (err) {
    webglUnavailable = true;
    webglAddon = null;
    console.warn("terminal: WebGL2 unavailable, using the DOM renderer", err);
  }
}

function disposeWebgl() {
  if (!webglAddon) return;
  const webgl = webglAddon;
  webglAddon = null;
  try {
    webgl.dispose();
  } catch {
    /* ignore */
  }
}

function fitAndNotifyServer() {
  if (!fitAddon) return;
  fitAddon.fit();
  if (ws?.readyState === WebSocket.OPEN && xtermInst) {
    ws.send(
      JSON.stringify({
        type: "resize",
        cols: xtermInst.cols,
        rows: xtermInst.rows,
      }),
    );
  }
}

function checkTerminalLiveOutput() {
  if (liveOutputWindow && shouldPauseTerminalLiveOutput(liveOutputWindow, Date.now())) {
    stopTerminalLiveOutput(true);
    return;
  }
  liveOutputTimer = null;
  liveOutputWindow = null;
}

function trackTerminalLiveOutput() {
  if (liveOutputPaused) return;
  const previousStartedAt = liveOutputWindow?.startedAt;
  liveOutputWindow = recordTerminalLiveOutput(liveOutputWindow, Date.now());
  if (previousStartedAt === liveOutputWindow.startedAt) return;
  if (liveOutputTimer) clearTimeout(liveOutputTimer);
  liveOutputTimer = setTimeout(checkTerminalLiveOutput, TERMINAL_LIVE_OUTPUT_LIMIT_MS);
}

function resumeTerminalLiveOutput() {
  if (!liveOutputPaused || !xtermInst) return;
  const announce = liveOutputCapped;
  liveOutputPaused = false;
  liveOutputCapped = false;
  liveOutputWindow = null;
  xtermInst.options.screenReaderMode = true;
  if (props.isVisible) scheduleMirrorRefresh(xtermInst);
  if (announce) announceA11y("Terminal live output resumed.");
}

function readBufferAll(xterm: Terminal): string {
  const lines: string[] = [];
  const buffer = xterm.buffer.active;
  for (let i = 0; i < buffer.length; i++) {
    const line = buffer.getLine(i);
    if (line) lines.push(line.translateToString(true));
  }
  return lines.join("\n").replace(/\s+$/, "");
}

function shouldRefreshMirror(): boolean {
  if (!props.isVisible || !xtermInst) return false;
  return Boolean(xtermInst.options.screenReaderMode) || document.activeElement === outputLogRef.value;
}

function refreshMirrorNow(xterm: Terminal) {
  if (mirrorTimer) {
    clearTimeout(mirrorTimer);
    mirrorTimer = null;
  }
  bufferText.value = readBufferAll(xterm);
}

function scheduleMirrorRefresh(xterm: Terminal) {
  if (mirrorTimer) return;
  // Throttle: shell bursts arrive as many small websocket frames.
  mirrorTimer = setTimeout(() => {
    mirrorTimer = null;
    if (xtermInst === xterm) {
      bufferText.value = readBufferAll(xterm);
    }
  }, 100);
}

function onOutputLogFocus() {
  if (xtermInst) refreshMirrorNow(xtermInst);
}

function focusOutputLog() {
  if (xtermInst) refreshMirrorNow(xtermInst);
  outputLogRef.value?.focus();
  announceA11y("Terminal output. Arrow to read. Tab returns to shell.");
}

function focusShell() {
  xtermInst?.focus();
  announceA11y("Shell input.");
}

function isElementFocusableVisible(el: HTMLElement): boolean {
  if (el === document.activeElement) return true;
  let node: HTMLElement | null = el;
  while (node) {
    if (node.hidden) return false;
    const style = window.getComputedStyle(node);
    if (style.display === "none" || style.visibility === "hidden") return false;
    node = node.parentElement;
  }
  return true;
}

function getFocusableCandidates(): HTMLElement[] {
  return Array.from(
    document.querySelectorAll<HTMLElement>(
      'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex="0"]',
    ),
  ).filter(isElementFocusableVisible);
}

function leaveTerminalForward() {
  const panel = containerRef.value?.closest(".terminal-panel, .herds-xterm-host");
  const candidates = getFocusableCandidates();

  if (panel) {
    const after = candidates.find(
      (el) =>
        !panel.contains(el) &&
        !!(panel.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING),
    );
    if (after) {
      after.focus();
      announceA11y("Left terminal.");
      return;
    }
  }
  const input = document.querySelector<HTMLElement>('[data-testid="message-input"]');
  if (input && isElementFocusableVisible(input)) {
    input.focus();
    announceA11y("Message input.");
    return;
  }
  announceA11y("Left terminal.");
}

function leaveTerminalBackward() {
  const boundary = containerRef.value;
  if (!boundary) return;
  const candidates = getFocusableCandidates();
  let before: HTMLElement | undefined;
  for (const el of candidates) {
    if (
      !boundary.contains(el) &&
      !!(boundary.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_PRECEDING)
    ) {
      before = el;
    }
  }
  if (before) {
    before.focus();
    announceA11y("Left terminal.");
  }
}

function onOutputLogKeydown(e: KeyboardEvent) {
  if (e.key === "Tab" && !e.metaKey && !e.ctrlKey && !e.altKey) {
    e.preventDefault();
    focusShell();
    return;
  }
  if (e.key === "Escape") {
    e.preventDefault();
    leaveTerminalForward();
    emit("escape");
  }
}

onMounted(() => {
  if (!containerRef.value) return;

  // Enable xterm's live region only while the shell has focus. A hidden or
  // background terminal must never interrupt navigation elsewhere in Shelley.
  // The full buffer remains available in the explicit read-only output log.
  const xterm = new Terminal({
    cursorBlink: true,
    fontSize: 14,
    fontFamily: FONT_FAMILY,
    theme: getTerminalTheme(props.isDark),
    scrollback: 10000,
    screenReaderMode: false,
    // Kitty keyboard protocol off. When xterm.js offers it, nvim turns it on,
    // and xterm.js then sends macOS Cmd shortcuts to the app as keys (Cmd+V
    // arrives as `<D-v>` instead of pasting).
    vtExtensions: { kittyKeyboard: false },
  } as ConstructorParameters<typeof Terminal>[0]);
  xtermInst = xterm;

  // Ensure control key combinations (like Ctrl-B for tmux) are passed
  // through to the terminal and not intercepted by the browser.
  xterm.attachCustomKeyEventHandler((e: KeyboardEvent) => {
    if (e.type !== "keydown") return true;

    // Tab: leave shell input → output log (do not send tab to shell for a11y).
    // Shift+Tab: exit backward cleanly out of shell input to avoid a focus trap.
    // Shell tab-completion: use Ctrl+I (same as Tab to the PTY) if needed.
    if (e.key === "Tab" && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      e.stopPropagation();
      if (e.shiftKey) leaveTerminalBackward();
      else focusOutputLog();
      return false;
    }

    // Escape: after a live-output cap, resume in place. Otherwise leave.
    if (e.key === "Escape" && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      e.stopPropagation();
      if (liveOutputCapped) {
        resumeTerminalLiveOutput();
        return false;
      }
      leaveTerminalForward();
      emit("escape");
      return false;
    }

    // Ctrl+I still sends tab to the shell for completion.
    if (e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey && (e.key === "i" || e.key === "I")) {
      e.preventDefault();
      return true;
    }

    // Cmd/Ctrl+A: never let the browser select the whole Shelley page
    // (Chrome + VO "select all" was painting the chat UI and stealing focus).
    // - Cmd+A (macOS): select the xterm buffer only, for copy.
    // - Ctrl+A (no meta): pass through as ^A (readline beginning-of-line).
    if ((e.key === "a" || e.key === "A") && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey) {
      e.preventDefault();
      e.stopPropagation();
      if (e.metaKey) {
        window.getSelection()?.removeAllRanges();
        xterm.selectAll();
        return false;
      }
      // bare Ctrl+A → shell
      return true;
    }

    // Cmd+C with an xterm selection: copy buffer text, not the DOM page.
    if ((e.key === "c" || e.key === "C") && e.metaKey && !e.altKey && !e.shiftKey) {
      const sel = xterm.getSelection();
      if (sel) {
        e.preventDefault();
        e.stopPropagation();
        void navigator.clipboard.writeText(sel);
        return false;
      }
    }

    // Allow Ctrl+Shift+C / Ctrl+Shift+V for copy/paste
    if (e.ctrlKey && e.shiftKey && (e.key === "C" || e.key === "V")) {
      return false; // Let browser handle it
    }
    // For all Ctrl+<key> combos (e.g. Ctrl-B for tmux prefix),
    // prevent the browser default and let xterm handle it.
    if (e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey) {
      e.preventDefault();
      return true; // Let xterm process it
    }
    return true;
  });

  fitAddon = new FitAddon();
  xterm.loadAddon(fitAddon);
  xterm.loadAddon(new WebLinksAddon());

  xterm.open(containerRef.value);
  if (props.isVisible) attachWebgl(xterm);
  fitAndNotifyServer();
  // xterm caches each glyph once (its width in the DOM renderer, its bitmap in
  // WebGL), so the icon font must be loaded before it joins the stack;
  // otherwise icons are cached as fallback glyphs, which in the DOM renderer
  // also push the rest of their row off the cell grid.
  void document.fonts?.load(`14px ${ICON_FONT}`, "\ue0a0")?.then(() => {
    if (xtermInst === xterm) xterm.options.fontFamily = `${FONT_FAMILY}, ${ICON_FONT}`;
  });

  handleShellFocus = resumeTerminalLiveOutput;
  handleShellBlur = () => stopTerminalLiveOutput(false);
  xterm.textarea?.addEventListener("focus", handleShellFocus);
  xterm.textarea?.addEventListener("blur", handleShellBlur);

  // Refresh the plain-text mirror only when screen reader mode (or log focus)
  // is active and the terminal is visible; never hook onRender (cursor blink).
  xterm.onWriteParsed(() => {
    if (shouldRefreshMirror()) scheduleMirrorRefresh(xterm);
  });

  emit("register", props.term.id, xterm, fitAndNotifyServer);

  // Mobile soft-keyboard fix: on touch devices the xterm helper textarea
  // can't be focused by tapping (it has pointer-events: none so the
  // viewport remains scrollable). Listen for pointerdown inside the
  // terminal area and focus xterm programmatically — this happens inside
  // a user gesture, which is what iOS/Android require to open the keyboard.
  handlePointerDown = (e: PointerEvent) => {
    // Only handle touch — pen/stylus shouldn't auto-summon the OSK, and
    // mouse already focuses xterm through its own handlers.
    if (e.pointerType !== "touch") return;
    xterm.focus();
  };
  containerRef.value.addEventListener("pointerdown", handlePointerDown);

  // Show the command as a banner so users can see and copy/paste what they
  // ran. Written client-side on every attach (the xterm buffer is fresh on
  // each mount, so there's no duplication).
  xterm.write(`\x1b[2m$ ${props.term.command}\x1b[0m\r\n`);

  // An unpersisted terminal's command ended with the websocket of the
  // instance that ran it; connecting again would run it a second time.
  if (props.term.unpersisted) {
    xterm.write("\x1b[33mThis terminal ended when its connection closed.\x1b[0m\r\n");
    settled = true;
    emit("status-change", props.term.id, "exited", null);
    ro = new ResizeObserver(fitAndNotifyServer);
    ro.observe(containerRef.value);
    return;
  }

  xterm.onData((data) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    // A paste is one onData string of any size; the server reads at most 32 KiB per message.
    for (const piece of splitInput(data))
      ws.send(JSON.stringify({ type: "input", data: piece }));
  });

  window.addEventListener("online", handleOnline);
  document.addEventListener("visibilitychange", handleVisibilityChange);

  connectSocket(false);

  ro = new ResizeObserver(fitAndNotifyServer);
  ro.observe(containerRef.value);
});

function clearReconnectTimer() {
  if (reconnectTimer) {
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
}

function scheduleReconnect() {
  if (unmounted || settled || !currentTermId) return;
  clearReconnectTimer();
  if (reconnectAttempt >= MAX_AUTO_RECONNECT_ATTEMPTS) {
    reconnecting.value = false;
    announceA11y("Terminal disconnected. Activate Reconnect to try again.");
    return;
  }
  reconnecting.value = true;
  const delay = Math.min(30_000, 1000 * Math.pow(2, reconnectAttempt));
  reconnectAttempt++;
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null;
    connectSocket(true);
  }, delay);
}

function reconnectNow() {
  if (unmounted || settled || !currentTermId) return;
  reconnectAttempt = 0;
  reconnecting.value = true;
  connectSocket(true);
}

function handleOnline() {
  if (disconnected.value && currentTermId && !settled && !unmounted) {
    reconnectNow();
  }
}

function handleVisibilityChange() {
  if (
    document.visibilityState === "visible" &&
    disconnected.value &&
    currentTermId &&
    !settled &&
    !unmounted
  ) {
    reconnectNow();
  }
}

function connectSocket(isReconnect: boolean) {
  const xterm = xtermInst;
  if (unmounted || settled || !xterm) return;
  if (isReconnect && !currentTermId) return;
  clearReconnectTimer();

  const previous = ws;
  if (previous) {
    ws = null;
    try {
      previous.close();
    } catch {
      /* ignore */
    }
  }

  const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
  // If we already have a persistent session id, reattach to it and nothing
  // else: sending cmd as well would let the server silently rerun the command
  // when the session has died. Otherwise spawn a new one with cmd+cwd.
  //
  // conversation_id comes from the terminal itself, not from whatever
  // conversation happens to be selected right now, so navigating while this
  // component mounts cannot record the wrong owner.
  const params = new URLSearchParams();
  if (currentTermId) {
    params.set("term_id", currentTermId);
  } else {
    params.set("cmd", props.term.command);
    params.set("cwd", props.term.cwd);
    params.set("close_on_exit", String(props.term.closeOnExit));
    if (props.term.conversationId) params.set("conversation_id", props.term.conversationId);
    if (props.workspaceId) params.set("workspace_id", props.workspaceId);
    if (props.model) params.set("model", props.model);
  }
  const wsUrl = `${protocol}//${window.location.host}/api/exec-ws?${params.toString()}`;
  const socket = new WebSocket(wsUrl);
  ws = socket;

  socket.onopen = () => {
    if (ws !== socket || unmounted) return;
    reconnectAttempt = 0;
    disconnected.value = false;
    reconnecting.value = false;
    socket.send(JSON.stringify({ type: "init", cols: xterm.cols, rows: xterm.rows }));
    emit("status-change", props.term.id, "running", null);
    if (isReconnect) announceA11y("Terminal reconnected.");
  };

  socket.onmessage = (event) => {
    if (ws !== socket || unmounted) return;
    try {
      const msg = JSON.parse(event.data);
      if (msg.type === "output" && msg.data) {
        trackTerminalLiveOutput();
        xterm.write(base64ToUint8Array(msg.data));
      } else if (msg.type === "attached" && msg.term_id) {
        currentTermId = msg.term_id;
        emit("attached", props.term.id, msg.term_id, msg.close_on_exit);
      } else if (msg.type === "unpersisted") {
        currentTermId = null;
        const notice =
          "The disk is full, so this terminal ends if this page reloads or disconnects.";
        xterm.write(`\x1b[33m${notice}\x1b[0m\r\n`);
        announceA11y(notice);
        emit("attached", props.term.id, null, props.term.closeOnExit);
      } else if (msg.type === "exit") {
        const code = parseInt(msg.data, 10) || 0;
        const color = code === 0 ? "32" : "31";
        xterm.write(
          `\r\n\x1b[2;${color}m${props.term.command} completed with exit code ${code}\x1b[0m\r\n`,
        );
        settled = true;
        disconnected.value = false;
        reconnecting.value = false;
        clearReconnectTimer();
        emit("status-change", props.term.id, "exited", code);
      } else if (msg.type === "error") {
        xterm.write(`\r\n\x1b[31mError: ${msg.data}\x1b[0m\r\n`);
        settled = true;
        disconnected.value = false;
        reconnecting.value = false;
        clearReconnectTimer();
        emit("status-change", props.term.id, "error", null);
      }
    } catch (err) {
      console.error("Failed to parse terminal message:", err);
    }
  };

  socket.onerror = (event) => {
    if (ws !== socket || unmounted) return;
    console.error("WebSocket error:", event);
  };
  socket.onclose = () => {
    if (ws !== socket || unmounted || settled) return;
    ws = null;
    // Persistent dtach sessions survive dropped sockets: auto-reconnect by
    // term_id without ever re-running the original command.
    if (currentTermId && !props.term.unpersisted) {
      disconnected.value = true;
      emit("status-change", props.term.id, "connecting", null);
      scheduleReconnect();
      return;
    }
    // An explicit exit or error already told us how this terminal finished;
    // otherwise report the unpersisted session as exited.
    emit("status-change", props.term.id, "exited", null);
  };
}

onUnmounted(() => {
  unmounted = true;
  clearReconnectTimer();
  window.removeEventListener("online", handleOnline);
  document.removeEventListener("visibilitychange", handleVisibilityChange);
  ro?.disconnect();
  if (mirrorTimer) clearTimeout(mirrorTimer);
  if (liveOutputTimer) clearTimeout(liveOutputTimer);
  if (handlePointerDown && containerRef.value) {
    containerRef.value.removeEventListener("pointerdown", handlePointerDown);
  }
  if (handleShellFocus) xtermInst?.textarea?.removeEventListener("focus", handleShellFocus);
  if (handleShellBlur) xtermInst?.textarea?.removeEventListener("blur", handleShellBlur);
  const activeSocket = ws;
  ws = null;
  activeSocket?.close();
  disposeWebgl();
  xtermInst?.dispose();
  xtermInst = null;
  emit("unregister", props.term.id);
});

watch(
  () => props.term.termId,
  (termId) => {
    if (termId) currentTermId = termId;
  },
);

// Update theme (React effect on [isDark]).
watch(
  () => props.isDark,
  (dark) => {
    if (xtermInst) {
      xtermInst.options.theme = getTerminalTheme(dark);
    }
  },
);

// Manage WebGL context & refit when visibility changes.
watch(
  () => props.isVisible,
  (visible) => {
    if (visible) {
      if (xtermInst) attachWebgl(xtermInst);
      if (fitAddon) {
        setTimeout(() => fitAndNotifyServer(), 20);
      }
      if (xtermInst && shouldRefreshMirror()) scheduleMirrorRefresh(xtermInst);
    } else {
      disposeWebgl();
    }
  },
);
</script>

<style scoped>
.terminal-instance-reconnect-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 0.3rem 0.6rem;
  font-size: var(--font-size-12, 0.75rem);
  color: var(--warning-text, #f59e0b);
  background: var(--bg-secondary, rgba(0, 0, 0, 0.25));
  border-bottom: 1px solid var(--border, rgba(255, 255, 255, 0.12));
}

.terminal-instance-reconnect-btn {
  padding: 0.2rem 0.55rem;
  border: 1px solid currentColor;
  border-radius: 4px;
  background: transparent;
  color: inherit;
  cursor: pointer;
  font-size: inherit;
}

.terminal-instance-reconnect-btn:hover,
.terminal-instance-reconnect-btn:focus-visible {
  background: var(--bg-tertiary, rgba(255, 255, 255, 0.1));
}
</style>
