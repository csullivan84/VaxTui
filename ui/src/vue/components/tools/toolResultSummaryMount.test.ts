// What a screen reader meets first in a completed tool card: the summary line,
// in the collapsed sr-only region and in the expanded (screen reader mode) one.
import assert from "node:assert/strict";
import { mountVueComponent } from "../../../../scripts/vue-component-test";

const failed = {
  toolInput: { command: "go test ./..." },
  toolResult: [
    {
      ID: "",
      Type: 2,
      Text: "[command failed: exit status 1]\nok a\n--- FAIL: TestBar (0.00s)\nFAIL",
    },
  ],
  hasError: true,
  isRunning: false,
  display: { workingDir: "/src", exitCode: 1 },
};
const summary = "Summary: 3 lines, exit 1, first error: --- FAIL: TestBar (0.00s)";

function firstText(region: Element | null) {
  assert.ok(region, "region is rendered");
  return region.firstElementChild?.textContent?.trim();
}

// Screen reader mode is on by default: the expanded region opens with the summary,
// before the working directory and the command.
let bash = await mountVueComponent("src/vue/components/tools/BashTool.vue", failed);
const win = bash.window;
assert.equal(firstText(bash.container.querySelector('[data-testid="bash-tool-details"]')), summary);
assert.equal(bash.container.querySelector('[data-testid="bash-tool-output-sr"]'), null);
assert.equal(bash.container.querySelector(".tool-result-summary-row"), null, "no second copy");
const header = bash.container.querySelector(".bash-tool-header");
assert.equal(
  header?.getAttribute("aria-label"),
  "Collapse terminal output for `go test ./...`, failed, exit code 1",
  "the header's name stays short",
);
bash.close();

// Screen reader mode off: the collapsed sr-only region opens with the summary,
// and the visible copy is hidden from assistive tech.
win.localStorage.setItem("shelley-screen-reader-mode", "0");
bash = await mountVueComponent("src/vue/components/tools/BashTool.vue", failed);
assert.equal(
  firstText(bash.container.querySelector('[data-testid="bash-tool-output-sr"]')),
  summary,
);
const row = bash.container.querySelector(".tool-result-summary-row");
assert.equal(row?.textContent?.trim(), summary);
assert.equal(row?.getAttribute("aria-hidden"), "true");
bash.close();

// The shared body used by generic tools: summary first in both states.
win.localStorage.setItem("shelley-screen-reader-mode", "0");
const body = await mountVueComponent("src/vue/components/tools/ToolAccessibleBody.vue", {
  expanded: false,
  label: "Tool output for mcp_tool",
  plainText: "Output (Error):\nboom",
  summary: "Summary: 1 line, failed, first error: boom",
});
assert.equal(
  firstText(body.container.querySelector('[data-testid="tool-output-sr"]')),
  "Summary: 1 line, failed, first error: boom",
);
assert.equal(
  body.container.querySelector(".tool-result-summary-row")?.getAttribute("aria-hidden"),
  "true",
);
body.props.expanded = true;
await body.flush();
assert.equal(body.container.querySelector('[data-testid="tool-output-sr"]'), null);
assert.equal(body.container.querySelector(".tool-result-summary-row"), null);
assert.equal(
  firstText(body.container.querySelector('[data-testid="tool-details-accessible"]')),
  "Summary: 1 line, failed, first error: boom",
);
body.close();

console.log("toolResultSummaryMount tests passed");
