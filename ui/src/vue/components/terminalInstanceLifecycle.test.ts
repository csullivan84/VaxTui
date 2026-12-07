import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

interface FakeSocket {
  url: string;
  readyState: number;
  sent: string[];
  onopen: (() => void) | null;
  onmessage: ((event: { data: string }) => void) | null;
  onerror: ((event: unknown) => void) | null;
  onclose: (() => void) | null;
  send(data: string): void;
  close(): void;
}

const sockets: FakeSocket[] = [];
const originalWebSocket = globalThis.WebSocket;
const originalResizeObserver = globalThis.ResizeObserver;

class MockWebSocket implements FakeSocket {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSING = 2;
  static CLOSED = 3;
  readyState = MockWebSocket.CONNECTING;
  sent: string[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onerror: ((event: unknown) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor(public url: string) {
    sockets.push(this);
  }
  send(data: string) {
    this.sent.push(data);
  }
  close() {
    this.readyState = MockWebSocket.CLOSED;
  }
}

class MockResizeObserver {
  observe() {}
  disconnect() {}
}

globalThis.WebSocket = MockWebSocket as unknown as typeof WebSocket;
globalThis.ResizeObserver = MockResizeObserver as unknown as typeof ResizeObserver;

interface MockTermState {
  onRenderRegistered: boolean;
  onWriteParsedListeners: Array<() => void>;
  customKeyHandler: ((e: KeyboardEvent) => boolean) | null;
  lines: string[];
  webglCreated: number;
  webglDisposed: number;
  options: Record<string, unknown>;
  textarea: HTMLTextAreaElement | null;
  focused: number;
}

const mockState: MockTermState = {
  onRenderRegistered: false,
  onWriteParsedListeners: [],
  customKeyHandler: null,
  lines: [],
  webglCreated: 0,
  webglDisposed: 0,
  options: { screenReaderMode: false },
  textarea: null,
  focused: 0,
};
(globalThis as Record<string, unknown>).__termInstanceTest = mockState;

const xtermStub = `
export class Terminal {
  constructor(opts) {
    this.options = Object.assign({ screenReaderMode: false }, opts || {});
    this.cols = 80;
    this.rows = 24;
    this.textarea = null;
    this.buffer = {
      active: {
        get length() { return globalThis.__termInstanceTest.lines.length; },
        getLine(i) {
          const text = globalThis.__termInstanceTest.lines[i];
          return text === undefined ? null : { translateToString: () => text };
        },
      },
    };
    globalThis.__termInstanceTest.options = this.options;
  }
  open(el) {
    const ta = document.createElement('textarea');
    el.appendChild(ta);
    this.textarea = ta;
    globalThis.__termInstanceTest.textarea = ta;
  }
  focus() {
    globalThis.__termInstanceTest.focused++;
    this.textarea?.focus();
  }
  loadAddon() {}
  attachCustomKeyEventHandler(fn) { globalThis.__termInstanceTest.customKeyHandler = fn; }
  onRender() { globalThis.__termInstanceTest.onRenderRegistered = true; }
  onWriteParsed(fn) { globalThis.__termInstanceTest.onWriteParsedListeners.push(fn); }
  onData() {}
  write(data) {
    const str = typeof data === 'string' ? data : new TextDecoder().decode(data);
    globalThis.__termInstanceTest.lines.push(str);
    for (const fn of globalThis.__termInstanceTest.onWriteParsedListeners) fn();
  }
  getSelection() { return ''; }
  selectAll() {}
  dispose() {}
}
`;

const webglStub = `
export class WebglAddon {
  constructor() { globalThis.__termInstanceTest.webglCreated++; }
  onContextLoss() {}
  dispose() { globalThis.__termInstanceTest.webglDisposed++; }
}
`;

const fitStub = `export class FitAddon { fit() {} }`;
const linksStub = `export class WebLinksAddon {}`;

let escapedCount = 0;
const statuses: Array<{ status: string; code: number | null }> = [];

const fixture = await mountVueComponent(
  "src/vue/components/TerminalInstance.vue",
  {
    term: {
      id: "t-local",
      command: "bash",
      closeOnExit: false,
      cwd: "/tmp",
      createdAt: new Date(),
      conversationId: "c1",
      termId: "persist-123",
    },
    isVisible: false,
    isDark: true,
    onEscape: () => {
      escapedCount++;
    },
    "onStatus-change": (_id: string, status: string, code: number | null) => {
      statuses.push({ status, code });
    },
  },
  {
    moduleStubs: {
      "@xterm/xterm": xtermStub,
      "@xterm/addon-webgl": webglStub,
      "@xterm/addon-fit": fitStub,
      "@xterm/addon-web-links": linksStub,
    },
  },
);

try {
  // 1. WebGL is NOT attached while isVisible is false
  assert.equal(mockState.webglCreated, 0, "hidden terminal does not create WebGL context");
  // 2. onRender is NOT hooked
  assert.equal(mockState.onRenderRegistered, false, "xterm.onRender must not be hooked");

  // Show terminal -> WebGL attaches
  fixture.props.isVisible = true;
  await fixture.flush();
  assert.equal(mockState.webglCreated, 1, "WebGL attaches when visible");
  assert.equal(mockState.webglDisposed, 0);

  // Hide terminal -> WebGL disposes
  fixture.props.isVisible = false;
  await fixture.flush();
  assert.equal(mockState.webglDisposed, 1, "WebGL disposes when hidden");

  // Re-show terminal -> WebGL re-attaches
  fixture.props.isVisible = true;
  await fixture.flush();
  assert.equal(mockState.webglCreated, 2, "WebGL re-attaches when shown again");

  // 3. Lazy a11y mirror: while screenReaderMode is false, output doesn't eagerly populate buffer
  const log = fixture.container.querySelector<HTMLPreElement>(".terminal-instance-a11y-log");
  assert.ok(log);
  assert.equal(log.textContent, "(no output yet)");
  // Focusing the log refreshes lazily and synchronously
  log.focus();
  await fixture.flush();
  assert.match(log.textContent ?? "", /\$ bash/);

  // 4. WebSocket unexpected drop on persistent terminal shows Reconnect button & reconnects by term_id
  assert.equal(sockets.length, 1);
  assert.match(sockets[0].url, /term_id=persist-123/);
  sockets[0].readyState = MockWebSocket.OPEN;
  sockets[0].onopen?.();
  await fixture.flush();
  assert.equal(statuses.at(-1)?.status, "running");

  // Unexpected close -> disconnected state with Reconnect button, status = connecting (not exited)
  sockets[0].readyState = MockWebSocket.CLOSED;
  sockets[0].onclose?.();
  await fixture.flush();
  assert.equal(statuses.at(-1)?.status, "connecting");
  const reconnectBtn = fixture.container.querySelector<HTMLButtonElement>(
    ".terminal-instance-reconnect-btn",
  );
  assert.ok(reconnectBtn, "Reconnect button is rendered when disconnected");

  // Clicking Reconnect opens a new WebSocket using term_id only (no cmd rerun)
  reconnectBtn.click();
  await fixture.flush();
  assert.equal(sockets.length, 2);
  assert.match(sockets[1].url, /term_id=persist-123/);
  assert.doesNotMatch(sockets[1].url, /cmd=/);
  sockets[1].readyState = MockWebSocket.OPEN;
  sockets[1].onopen?.();
  await fixture.flush();
  assert.equal(
    fixture.container.querySelector(".terminal-instance-reconnect-btn"),
    null,
    "Reconnect bar clears on open",
  );

  // Unexpected drop + online event triggers immediate reconnect
  sockets[1].readyState = MockWebSocket.CLOSED;
  sockets[1].onclose?.();
  await fixture.flush();
  fixture.window.dispatchEvent(new Event("online"));
  await fixture.flush();
  assert.equal(sockets.length, 3, "online event resumes reconnect immediately");
  sockets[2].readyState = MockWebSocket.OPEN;
  sockets[2].onopen?.();
  await fixture.flush();

  // Explicit server exit settles session so subsequent close does NOT reconnect
  sockets[2].onmessage?.({ data: JSON.stringify({ type: "exit", data: "0" }) });
  sockets[2].readyState = MockWebSocket.CLOSED;
  sockets[2].onclose?.();
  await fixture.flush();
  assert.equal(sockets.length, 3, "no reconnect after process exit");
  assert.equal(fixture.container.querySelector(".terminal-instance-reconnect-btn"), null);

  // 5. Shift+Tab exits backward to preceding focusable element; Escape emits escape
  const beforeBtn = fixture.document.createElement("button");
  beforeBtn.textContent = "Before";
  const afterBtn = fixture.document.createElement("button");
  afterBtn.textContent = "After";
  const host = fixture.document.createElement("div");
  host.className = "herds-xterm-host";
  fixture.container.prepend(beforeBtn);
  fixture.container.append(afterBtn);
  // Move terminal-instance inside .herds-xterm-host to test herds support
  const instanceEl = fixture.container.querySelector(".terminal-instance");
  assert.ok(instanceEl);
  host.append(instanceEl);
  beforeBtn.after(host);

  assert.ok(mockState.customKeyHandler);
  mockState.textarea?.focus();
  mockState.customKeyHandler(
    new KeyboardEvent("keydown", { key: "Tab", shiftKey: true, cancelable: true }),
  );
  assert.equal(fixture.document.activeElement, beforeBtn, "Shift+Tab exits backward cleanly");

  mockState.textarea?.focus();
  mockState.customKeyHandler(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
  assert.equal(escapedCount, 1, "Escape emits escape event");
  assert.equal(fixture.document.activeElement, afterBtn, "Escape leaves .herds-xterm-host forward");
} finally {
  fixture.close();
  delete (globalThis as Record<string, unknown>).__termInstanceTest;
  globalThis.WebSocket = originalWebSocket;
  globalThis.ResizeObserver = originalResizeObserver;
}
console.log("TerminalInstance lifecycle, reconnect, mirror, WebGL, and keyboard tests passed");
