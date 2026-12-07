import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
import { build } from "esbuild";
import vuePlugin from "esbuild-plugin-vue3";
import { mountVueComponent } from "../../../scripts/vue-component-test";
import { A11Y_ANNOUNCE_EVENT } from "../../services/a11yAnnouncer";

// Deterministic fake timers for StatusAnnouncer's clear-then-set timer (no sleeps).
interface ScheduledTimer {
  id: number;
  fireAt: number;
  fn: () => void;
}
let fakeNow = 0;
let nextTimerId = 1;
let scheduledTimers: ScheduledTimer[] = [];
const realSetTimeout = globalThis.setTimeout;
const realClearTimeout = globalThis.clearTimeout;

function installFakeTimers() {
  fakeNow = 0;
  nextTimerId = 1;
  scheduledTimers = [];
  globalThis.setTimeout = ((fn: () => void, delay = 0) => {
    const id = nextTimerId++;
    scheduledTimers.push({ id, fireAt: fakeNow + Number(delay), fn });
    return id as unknown as ReturnType<typeof setTimeout>;
  }) as typeof setTimeout;
  globalThis.clearTimeout = ((id: ReturnType<typeof setTimeout>) => {
    scheduledTimers = scheduledTimers.filter((t) => t.id !== (id as unknown as number));
  }) as typeof clearTimeout;
}

function advanceFakeTimers(ms: number) {
  const target = fakeNow + ms;
  for (;;) {
    const due = scheduledTimers.filter((t) => t.fireAt <= target).sort((a, b) => a.fireAt - b.fireAt);
    if (due.length === 0) break;
    const next = due[0];
    scheduledTimers = scheduledTimers.filter((t) => t.id !== next.id);
    fakeNow = next.fireAt;
    next.fn();
  }
  fakeNow = target;
}

function restoreRealTimers() {
  globalThis.setTimeout = realSetTimeout;
  globalThis.clearTimeout = realClearTimeout;
  scheduledTimers = [];
}

installFakeTimers();
const fixture = await mountVueComponent("src/vue/components/StatusAnnouncer.vue", {
  agentWorking: false,
  interrupted: false,
});
const flushWithCommit = async () => {
  await fixture.flush();
  advanceFakeTimers(35);
  await fixture.flush();
};
try {
  const polite = fixture.container.querySelector('[data-testid="status-announcer-polite"]');
  const assertive = fixture.container.querySelector('[data-testid="status-announcer-assertive"]');
  assert.ok(polite, "polite live region exists persistently");
  assert.ok(assertive, "assertive live region exists persistently");
  assert.equal(polite.getAttribute("aria-live"), "polite");
  assert.equal(polite.getAttribute("aria-atomic"), "true");
  assert.equal(polite.getAttribute("aria-hidden"), null, "polite region is never aria-hidden");
  assert.equal(assertive.getAttribute("aria-live"), "assertive");
  assert.equal(assertive.getAttribute("aria-atomic"), "true");
  assert.equal(assertive.getAttribute("aria-hidden"), null, "assertive region is never aria-hidden");

  fixture.props.interrupted = true;
  await flushWithCommit();
  assert.equal(polite.textContent?.trim(), "Conversation interrupted. Continue is available.");

  fixture.props.agentWorking = true;
  fixture.props.interrupted = false;
  await flushWithCommit();
  fixture.props.agentWorking = false;
  fixture.props.interrupted = true;
  await flushWithCommit();
  assert.equal(polite.textContent?.trim(), "Conversation interrupted. Continue is available.");
  assert.ok(
    !polite.textContent?.includes("finished"),
    "interruption is not announced as successful completion",
  );

  // Suspension while reviewing transcript: background polite updates defer,
  // but assertive alerts and immediate user-action feedback speak at once,
  // and polite updates never clobber an active assertive alert.
  const transcript = fixture.document.createElement("div");
  transcript.setAttribute("data-a11y-transcript", "");
  const messageBtn = fixture.document.createElement("button");
  transcript.append(messageBtn);
  fixture.document.body.append(transcript);
  try {
    messageBtn.focus();
    messageBtn.dispatchEvent(new fixture.window.FocusEvent("focusin", { bubbles: true }));

    fixture.window.dispatchEvent(
      new fixture.window.CustomEvent(A11Y_ANNOUNCE_EVENT, {
        detail: { text: "Background update", politeness: "polite" },
      }),
    );
    await flushWithCommit();
    assert.notEqual(
      polite.textContent?.trim(),
      "Background update",
      "background polite updates suspend while reviewing transcript",
    );

    fixture.window.dispatchEvent(
      new fixture.window.CustomEvent(A11Y_ANNOUNCE_EVENT, {
        detail: { text: "Urgent failure", politeness: "assertive" },
      }),
    );
    await flushWithCommit();
    assert.equal(
      assertive.textContent?.trim(),
      "Urgent failure",
      "assertive alerts bypass transcript-review suspension",
    );

    fixture.window.dispatchEvent(
      new fixture.window.CustomEvent(A11Y_ANNOUNCE_EVENT, {
        detail: { text: "Copied message.", politeness: "polite", immediate: true },
      }),
    );
    await flushWithCommit();
    assert.equal(
      polite.textContent?.trim(),
      "Copied message.",
      "direct user-action feedback bypasses transcript-review suspension",
    );
    assert.equal(
      assertive.textContent?.trim(),
      "Urgent failure",
      "polite updates never overwrite the assertive channel",
    );

    messageBtn.blur();
    fixture.document.body.focus();
    messageBtn.dispatchEvent(new fixture.window.FocusEvent("focusout", { bubbles: true }));
    await flushWithCommit();
    assert.equal(
      polite.textContent?.trim(),
      "While you were reviewing: Background update",
      "deferred background update catches up when leaving transcript",
    );
  } finally {
    transcript.remove();
  }
} finally {
  fixture.close();
}
console.log("StatusAnnouncer rendered interrupted-turn and dual-channel contract passed");

// ChatInterface gives both components the same error/stream state. Compile a
// parent with the real StatusAnnouncer and ChatStatusContent (rather than
// stubbing either) so this verifies the visible-status/canonical-announcer
// boundary. The nested status controls are irrelevant to this contract.
const componentsDir = fileURLToPath(new URL(".", import.meta.url));
const statusAnnouncerPath = fileURLToPath(new URL("./StatusAnnouncer.vue", import.meta.url));
const chatStatusPath = fileURLToPath(new URL("./ChatStatusContent.vue", import.meta.url));
const animatedWorkingPath = fileURLToPath(new URL("./AnimatedWorkingStatus.vue", import.meta.url));
const i18nPath = fileURLToPath(new URL("../composables/i18n.ts", import.meta.url));
const pairBuild = await build({
  stdin: {
    contents: `
      import { defineComponent, h } from "vue";
      import StatusAnnouncer from ${JSON.stringify(statusAnnouncerPath)};
      import ChatStatusContent from ${JSON.stringify(chatStatusPath)};
      import { i18nPlugin } from ${JSON.stringify(i18nPath)};
      const noOp = () => {};
      export { i18nPlugin };
      export default defineComponent({
        props: {
          agentWorking: Boolean, interrupted: Boolean, streamStatus: String,
          error: String, noModels: Boolean,
        },
        setup(props) {
          return () => [
            h(StatusAnnouncer, {
              agentWorking: props.agentWorking,
              interrupted: props.interrupted,
              streamStatus: props.streamStatus,
              error: props.error,
            }),
            h(ChatStatusContent, {
              conversationId: "fixture-conversation", streamStatus: props.streamStatus,
              error: props.error, agentWorking: props.agentWorking, working: props.agentWorking,
              interrupted: props.interrupted,
              resumingInterrupted: false, cancelling: false, selectedCwd: "/fixture",
              contextWindowSize: 0, maxContextTokens: 0, usageEntries: [], otherUsageRows: [],
              messages: [], hostname: "fixture", models: props.noModels ? [] : [{ id: "fixture-model" }],
              selectedModel: "fixture-model", sending: false, refreshingModels: false,
              thinkingLevel: "default", cwdError: null,
              knob: { profiles: [], profile: "", changes: [], toolChanges: [], selectProfile: async () => {}, updateProfile: async () => {}, saveAsProfile: async () => {}, configureTools: noOp, editProfiles: noOp }, onUnarchive: noOp, onClearError: noOp,
              onCancel: noOp, onResumeInterrupted: noOp, onStartNewGeneration: noOp,
              onSelectModel: noOp, onSelectCombination: noOp, onSwitchConversationModel: noOp,
              onSwitchConversationCombination: noOp, onSwitchConversationThinkingLevel: noOp,
              onManageModels: noOp, onRefreshModels: noOp, onThinkingChange: noOp,
              onOpenDirectoryPicker: noOp, onUsageNeeded: noOp,
            }),
          ];
        },
      });
    `,
    resolveDir: componentsDir,
    loader: "ts",
  },
  bundle: true,
  write: false,
  outfile: "/tmp/shelley-status-pair-test.cjs",
  platform: "node",
  format: "cjs",
  external: ["vue"],
  plugins: [
    {
      name: "stub-unrelated-status-children",
      setup(builder) {
        builder.onResolve({ filter: /\.vue$/ }, (args) => {
          const resolved = fileURLToPath(new URL(args.path, `file://${args.resolveDir}/`));
          if (
            resolved === statusAnnouncerPath ||
            resolved === chatStatusPath ||
            resolved === animatedWorkingPath
          )
            return undefined;
          return { path: args.path, namespace: "status-child-stub" };
        });
        builder.onLoad({ filter: /.*/, namespace: "status-child-stub" }, () => ({
          contents: "export default { render() { return null; } };",
          loader: "js",
        }));
      },
    },
    vuePlugin(),
  ],
});
const pairOutput = pairBuild.outputFiles.find((file) => file.path.endsWith(".cjs"));
assert.ok(pairOutput, "the real status pair compiles");
const require = createRequire(new URL("../../../package.json", import.meta.url));
const compiled = { exports: {} as { default: import("vue").Component; i18nPlugin: import("vue").Plugin } };
new Function("require", "module", "exports", pairOutput.text)(require, compiled, compiled.exports);
const vue = require("vue") as typeof import("vue");
const pairProps = vue.reactive({
  agentWorking: false,
  interrupted: false,
  streamStatus: "connected",
  error: null as string | null,
  noModels: false,
});
const pairApp = vue.createApp({ render: () => vue.h(compiled.exports.default, pairProps) });
pairApp.use(compiled.exports.i18nPlugin);
pairApp.directive("tooltip", {});
const pairContainer = document.createElement("main");
document.body.append(pairContainer);
pairApp.mount(pairContainer);
const flushPair = async () => {
  await vue.nextTick();
  await Promise.resolve();
  advanceFakeTimers(35);
  await vue.nextTick();
};
try {
  const polite = () => pairContainer.querySelector<HTMLElement>('[data-testid="status-announcer-polite"]');
  const assertive = () =>
    pairContainer.querySelector<HTMLElement>('[data-testid="status-announcer-assertive"]');

  for (const streamStatus of ["connected", "disconnected", "reconnecting"]) {
    const message = `Fixture error while ${streamStatus}`;
    pairProps.streamStatus = streamStatus;
    pairProps.error = message;
    await flushPair();
    assert.equal(assertive()?.textContent?.trim(), message, `${streamStatus} error is announced`);
    assert.equal(assertive()?.getAttribute("aria-live"), "assertive");
    assert.equal(pairContainer.querySelectorAll('[role="alert"], [aria-live="assertive"]').length, 1);
    assert.equal(pairContainer.querySelector(".status-error")?.textContent?.trim(), message);
    pairProps.error = null;
    await flushPair();
  }

  pairProps.noModels = true;
  pairProps.error = "Fixture model setup error";
  await flushPair();
  assert.equal(
    pairContainer.querySelector(".status-no-models")?.textContent?.trim(),
    "Fixture model setup error",
  );
  assert.equal(assertive()?.textContent?.trim(), "Fixture model setup error");
  assert.equal(pairContainer.querySelectorAll('[role="alert"], [aria-live="assertive"]').length, 1);
  pairProps.error = null;
  pairProps.noModels = false;
  pairProps.streamStatus = "connected";
  await flushPair();

  pairProps.interrupted = true;
  await flushPair();
  assert.equal(
    polite()?.textContent?.trim(),
    "Conversation interrupted. Continue is available.",
  );
  assert.equal(
    [...pairContainer.querySelectorAll<HTMLElement>('[role="status"], [aria-live]')].filter(
      (element) => element.getAttribute("aria-live") !== "off",
    ).length,
    2,
    "StatusAnnouncer owns the only two non-off live regions (polite + assertive)",
  );
  const visibleInterrupted = pairContainer.querySelector('[data-testid="conversation-interrupted"]');
  assert.match(visibleInterrupted?.textContent ?? "", /Conversation Interrupted/);
  assert.ok(visibleInterrupted?.querySelector("button"), "Continue stays reachable in the visible status");
  pairProps.interrupted = false;
  await flushPair();

  // The error matrix ends on reconnecting; return to connected first so this
  // checks a real stream transition rather than reusing the final matrix value.
  pairProps.streamStatus = "connected";
  await flushPair();
  pairProps.streamStatus = "reconnecting";
  await flushPair();
  assert.equal(polite()?.textContent?.trim(), "Reconnecting");
  pairProps.streamStatus = "disconnected";
  await flushPair();
  assert.equal(assertive()?.textContent?.trim(), "Disconnected");
  pairProps.streamStatus = "connected";
  await flushPair();
  assert.equal(polite()?.textContent?.trim(), "Connected");

  pairProps.agentWorking = true;
  await flushPair();
  assert.equal(polite()?.textContent?.trim(), "Agent working");
  const agentThinking = pairContainer.querySelector('[data-testid="agent-thinking"]');
  assert.match(agentThinking?.textContent ?? "", /Agent working/);
  assert.equal(agentThinking?.getAttribute("role"), null, "AnimatedWorkingStatus has no rogue role=status");
  const visibleWorking = pairContainer.querySelector('[role="status"][aria-label="Agent status"]');
  assert.equal(visibleWorking?.getAttribute("aria-live"), "off");
  assert.equal(visibleWorking?.querySelector("button")?.getAttribute("aria-label"), "Stop");
  assert.equal(
    [...pairContainer.querySelectorAll<HTMLElement>('[role="status"], [aria-live]')].filter(
      (element) => element.closest("[aria-live]")?.getAttribute("aria-live") !== "off",
    ).length,
    2,
    "StatusAnnouncer owns the only non-off live regions while working",
  );
  pairProps.agentWorking = false;
  await flushPair();
  assert.equal(polite()?.textContent?.trim(), "Agent finished");
} finally {
  pairApp.unmount();
  pairContainer.remove();
  restoreRealTimers();
}
console.log("StatusAnnouncer + ChatStatusContent canonical announcement contract passed");
