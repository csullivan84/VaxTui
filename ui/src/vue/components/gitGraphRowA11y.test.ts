import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

const setup = await mountVueComponent("src/vue/components/CommentDialog.vue", {
  where: "setup",
  text: "",
});
setup.close();
const originalFetch = globalThis.fetch;
const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
HTMLElement.prototype.scrollIntoView = () => {};
globalThis.fetch = async () =>
  new Response(
    JSON.stringify({
      commits: [
        {
          hash: "0123456789abcdef",
          shortHash: "0123456",
          parents: [],
          subject: "Make graph rows reachable",
          author: "A User",
          email: "a@example.test",
          timestamp: 0,
          refs: [],
          isHead: true,
          hasTour: true,
        },
        {
          hash: "fedcba9876543210",
          shortHash: "fedcba9",
          parents: [],
          subject: "Second reachable commit",
          author: "A User",
          email: "a@example.test",
          timestamp: 0,
          refs: [],
          isHead: false,
        },
      ],
      gitRoot: "/repo",
      currentBranch: "main",
    }),
    { headers: { "content-type": "application/json" } },
  );

const view = await mountVueComponent("src/vue/components/GitGraphViewer.vue", {
  cwd: "/repo",
  isOpen: true,
  canOpenDiff: true,
});
try {
  await view.flush();
  const dialog = view.container.querySelector<HTMLElement>(".git-graph-container");
  assert.equal(dialog?.getAttribute("role"), "dialog", "GitGraphViewer exposes role=dialog");
  assert.equal(dialog?.getAttribute("aria-modal"), "true", "GitGraphViewer is aria-modal");
  assert.equal(dialog?.getAttribute("aria-label"), "Git graph", "GitGraphViewer has an accessible label");
  const list = view.container.querySelector(".git-graph-list");
  const row = view.container.querySelector<HTMLElement>(".git-graph-row");
  const rows = view.container.querySelectorAll<HTMLElement>(".git-graph-row");
  assert.equal(list?.getAttribute("role"), "list", "commit results expose a list");
  assert.equal(row?.getAttribute("role"), "listitem", "each commit is a list item");
  assert.equal(row?.getAttribute("tabindex"), "0", "selected commit is the active roving tab stop");
  assert.equal(rows[1]?.getAttribute("tabindex"), "-1", "unselected commit uses roving tabindex=-1");
  const laneSvg = row?.querySelector("svg.git-graph-svg");
  assert.equal(laneSvg?.getAttribute("aria-hidden"), "true", "inline lane SVG is hidden from screen readers");
  assert.equal(
    row?.getAttribute("aria-label"),
    "Commit 0123456: Make graph rows reachable",
    "each commit has a spoken label",
  );
  const tour = row?.querySelector<HTMLAnchorElement>('[data-testid="git-graph-tour-link"]');
  assert.ok(tour, "the real row tour link renders");
  tour.focus();
  const enter = new view.window.KeyboardEvent("keydown", {
    key: "Enter", bubbles: true, cancelable: true,
  });
  tour.dispatchEvent(enter);
  assert.equal(enter.defaultPrevented, false, "row keyboard handling must preserve native tour link activation");
  assert.equal(view.window.document.activeElement, tour, "row handler leaves link focus alone");
  const second = rows[1];
  assert.ok(second, "the second commit renders");
  second.dispatchEvent(new view.window.KeyboardEvent("keydown", { key: " ", bubbles: true }));
  await view.flush();
  assert.ok(second.classList.contains("git-graph-row-selected"), "Space selects the focused row");
  assert.equal(second.getAttribute("tabindex"), "0", "newly selected commit becomes the roving tab stop");
  assert.equal(row?.getAttribute("tabindex"), "-1", "previously selected commit drops to tabindex=-1");
} finally {
  view.close();
  globalThis.fetch = originalFetch;
  HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
}
console.log("GitGraphViewer commit row accessibility passed");
