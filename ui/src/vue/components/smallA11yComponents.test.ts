import { mountVueComponent } from "../../../scripts/vue-component-test";

function check(name: string, condition: boolean) {
  if (!condition) throw new Error(`FAIL: ${name}`);
}

async function run(name: string, test: () => Promise<void>) {
  try {
    await test();
    console.log(`✓ ${name}`);
  } catch (error) {
    console.error(`✗ ${name}`);
    throw error;
  }
}

await run("CommitTourMedia labels a video by filename", async () => {
  const view = await mountVueComponent("src/vue/components/CommitTourMedia.vue", {
    entry: { name: "demo.webm", blob: "0123456789abcdef", mime: "video/webm" },
    src: "/api/tour/demo.webm",
  });
  try {
    const video = view.container.querySelector("video");
    check("renders video", video instanceof view.window.HTMLVideoElement);
    check("video has filename label", video?.getAttribute("aria-label") === "Video: demo.webm");
  } finally {
    view.close();
  }
});

await run("ReviewRecordingBar has one live announcement role", async () => {
  const view = await mountVueComponent("src/vue/components/ReviewRecordingBar.vue", {
    busy: false,
    error: "Upload failed",
    pending: [],
    conversationId: "conversation",
  });
  try {
    const bar = view.container.querySelector("[data-testid=review-recording-bar]");
    const error = view.container.querySelector("[data-testid=review-recording-error]");
    check("error bar is assertive", bar?.getAttribute("role") === "alert");
    check("error does not nest another live role", error?.getAttribute("role") === null);
  } finally {
    view.close();
  }
});

await run("interrupted generic tool completion never claims success", async () => {
  const view = await mountVueComponent("src/vue/components/CoalescedToolCall.vue", {
    toolName: "future_tool",
    toolInput: { task: "work" },
    toolResult: "",
    hasResult: false,
    toolInterrupted: true,
  });
  try {
    const status = view.container.querySelector(".tool-result-status");
    check("completed status is present", status !== null);
    check("status describes interruption", status?.textContent?.includes("interrupted.") === true);
    check("status never claims success", status?.textContent?.includes("succeeded") === false);
    check("status glyph is hidden", status?.querySelector("[aria-hidden=true]") !== null);
  } finally {
    view.close();
  }
});

await run("specialized tool receives its interrupted execution state", async () => {
  const view = await mountVueComponent(
    "src/vue/components/CoalescedToolCall.vue",
    {
      toolName: "bash",
      toolInput: { command: "fixture-command" },
      toolResult: "",
      hasResult: false,
      toolInterrupted: true,
    },
    {
      childStubs: {
        "BashTool.vue": `import { h } from "vue"; export default {
        props: ["toolInterrupted"],
        render() { return h("p", { "data-testid": "interrupted-state" },
          this.toolInterrupted ? "interrupted" : "not interrupted"); }
      };`,
      },
    },
  );
  try {
    view.window.dispatchEvent(new view.window.Event("beforeprint"));
    await view.flush();
    check(
      "passes interrupted prop",
      view.container.querySelector("[data-testid=interrupted-state]")?.textContent ===
        "interrupted",
    );
  } finally {
    view.close();
  }
});

await run("Message error rows use role=article and keep MessageActionBar keyboard-reachable", async () => {
  const view = await mountVueComponent(
    "src/vue/components/Message.vue",
    {
      message: {
        message_id: "err-1",
        conversation_id: "c1",
        sequence_id: 1,
        type: "error",
        generation: 1,
        created_at: "2026-01-01T00:00:00Z",
        llm_data: JSON.stringify({ Role: 1, Content: [{ ID: "1", Type: 2, Text: "Past error" }] }),
      },
      onFork: () => {},
    },
    {
      childStubs: {
        "MessageActionBar.vue": `import { h } from "vue"; export default {
          props: ["visible", "copyLabel", "onCopy", "onShowUsage", "onFork"],
          render() { return h("div", { "data-action-bar": "", "data-visible": String(this.visible), "data-copy-label": this.copyLabel }); }
        };`,
      },
    },
  );
  try {
    const row = view.container.querySelector('[data-testid="message"]');
    check("error message uses role=article, not role=alert", row?.getAttribute("role") === "article");
    check("error message keeps aria-label", row?.getAttribute("aria-label") === "Error message");
    const bar = view.container.querySelector("[data-action-bar]");
    check("action bar is mounted in DOM without hover", bar !== null);
    check("action bar starts visually hidden", bar?.getAttribute("data-visible") === "false");
    check("copy label names error message", bar?.getAttribute("data-copy-label") === "Copy error message");
  } finally {
    view.close();
  }
});

await run("ModelChangeMessage bare branch has no rogue live region", async () => {
  const view = await mountVueComponent("src/vue/components/ModelChangeMessage.vue", {
    message: {
      message_id: "mc-1",
      conversation_id: "c1",
      sequence_id: 2,
      type: "modelchange",
      generation: 1,
      created_at: "2026-01-01T00:00:00Z",
      user_data: JSON.stringify({ text: "Currently using claude" }),
    },
  });
  try {
    const row = view.container.querySelector('[data-testid="message-modelchange"]');
    check("no role=status on historical bare modelchange", row?.getAttribute("role") === null);
    check("no aria-live on historical bare modelchange", row?.getAttribute("aria-live") === null);
  } finally {
    view.close();
  }
});

await run("PatchTool uses sibling header buttons, passes summary, and renders linear diff in SR mode", async () => {
  const view = await mountVueComponent(
    "src/vue/components/tools/PatchTool.vue",
    {
      toolInput: { path: "/tmp/demo.ts" },
      toolResult: [{ ID: "1", Type: 2, Text: "ok" }],
      isRunning: false,
      hasError: false,
      display: {
        path: "/tmp/demo.ts",
        diff: "--- a/demo.ts\n+++ b/demo.ts\n@@ -1,2 +1,2 @@\n-const oldVal = 1;\n+export function newFn() { return 2; }\n",
      },
    },
    {
      moduleStubs: {
        "@pierre/diffs":
          "export const getSingularPatch = () => null; export const parseDiffFromFile = () => null;",
        "../../composables/fileDiffInstance":
          "import { ref } from 'vue'; export function useFileDiffInstance() { return { rendered: ref(false) }; }",
      },
      childStubs: {
        "ToolAccessibleBody.vue": `import { h } from "vue"; export default {
          props: ["expanded", "label", "summary", "plainText"],
          render() { return h("div", { "data-testid": "stub-body", "data-summary": this.summary }, this.$slots.default?.()); }
        };`,
      },
    },
  );
  try {
    const toggle = view.container.querySelector("button.patch-tool-toggle");
    check("expand toggle is a native button", toggle !== null);
    check("toggle has aria-expanded", toggle?.getAttribute("aria-expanded") === "true");
    check("no nested buttons inside toggle", toggle?.querySelector("button") === null);
    check("no duplicate filename open-file button", view.container.querySelector(".patch-tool-open-file") === null);
    const body = view.container.querySelector('[data-testid="stub-body"]');
    check("summary includes line counts", body?.getAttribute("data-summary")?.includes("+1 −1 lines") === true);
    check(
      "screenReaderMode renders linear diff instead of shadow DOM host",
      view.container.querySelector('[data-testid="patch-tool-linear-diff"]') !== null &&
        view.container.querySelector(".patch-tool-diff-host") === null,
    );
  } finally {
    view.close();
  }
});

await run("BashTool and ToolAccessibleBody lazy-mount visual details on first expand", async () => {
  const view = await mountVueComponent("src/vue/components/tools/ToolAccessibleBody.vue", {
    expanded: false,
    label: "Tool output",
    plainText: "line 1",
    summary: "Summary: 1 line",
  });
  try {
    check(
      "ToolAccessibleBody does not mount visual details while collapsed",
      view.container.querySelector('[data-testid="tool-details-accessible"]') === null,
    );
    view.props.expanded = true;
    await view.flush();
    check(
      "ToolAccessibleBody mounts visual details on first expand",
      view.container.querySelector('[data-testid="tool-details-accessible"]') !== null,
    );
    view.props.expanded = false;
    await view.flush();
    check(
      "ToolAccessibleBody retains visual details via v-show after collapsing",
      view.container.querySelector('[data-testid="tool-details-accessible"]') !== null,
    );
  } finally {
    view.close();
  }
});

await run("CoalescedToolCall opens fallback details in SR mode and marks decorative SVGs aria-hidden", async () => {
  const view = await mountVueComponent("src/vue/components/CoalescedToolCall.vue", {
    toolName: "custom_mcp_tool",
    toolInput: { query: "hello" },
    toolResult: [{ ID: "1", Type: 2, Text: "result" }],
    hasResult: true,
    toolError: false,
  });
  try {
    const details = view.container.querySelector("details.tool-result-details");
    check("fallback details is open in screenReaderMode", details?.hasAttribute("open") === true);
    const svg = view.container.querySelector("svg.chat-tool-icon");
    check("decorative SVG has aria-hidden=true", svg?.getAttribute("aria-hidden") === "true");
  } finally {
    view.close();
  }
});
