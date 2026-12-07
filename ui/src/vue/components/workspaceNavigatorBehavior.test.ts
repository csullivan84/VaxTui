import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

interface Deferred<T> {
  promise: Promise<T>;
  resolve(value: T): void;
  reject(err: unknown): void;
}

interface NavHarness {
  findFilesCalls: Array<{ cwd: string; query: string }>;
  gitDiffsCalls: Array<{ cwd: string; deferred: Deferred<{ diffs: Array<{ id: string }>; gitRoot: string }> }>;
  gitGraphCalls: Array<{ cwd: string; deferred: Deferred<{ commits: Array<{ hash: string; shortHash: string; subject: string; author: string }> }> }>;
  commitDetailCalls: Array<{ cwd: string; hash: string }>;
  announcements: string[];
}

const nav: NavHarness = {
  findFilesCalls: [],
  gitDiffsCalls: [],
  gitGraphCalls: [],
  commitDetailCalls: [],
  announcements: [],
};
(globalThis as Record<string, unknown>).__navTest = nav;

const openedDiffs: string[] = [];

const fixture = await mountVueComponent(
  "src/vue/components/WorkspaceNavigator.vue",
  {
    cwd: "/repo-1",
    active: false,
    refreshNonce: 0,
    "onOpen-diff": (commit: string) => openedDiffs.push(commit),
  },
  {
    moduleStubs: {
      "primevue/button": `import { h } from 'vue';
        export default { props: ['label'], render() {
          return h('button', { type: 'button' }, this.label);
        } };`,
      "../../services/a11yAnnouncer": `export function announceA11y(text) {
        globalThis.__navTest.announcements.push(text);
      }`,
      "../../services/api": `export const api = {
        async findFiles(cwd, query) {
          globalThis.__navTest.findFilesCalls.push({ cwd, query });
          return { matches: [{ path: 'src/app.ts' }, { path: 'README.md' }], truncated: false };
        },
        getGitDiffs(cwd) {
          let resolve, reject;
          const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
          globalThis.__navTest.gitDiffsCalls.push({ cwd, deferred: { promise, resolve, reject } });
          return promise;
        },
        async getGitDiffFiles(_diffId, cwd) {
          return cwd === '/repo-1'
            ? [{ path: 'src/app.ts', status: 'modified' }]
            : [{ path: 'README.md', status: 'added' }];
        },
        getGitGraph(cwd) {
          let resolve, reject;
          const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
          globalThis.__navTest.gitGraphCalls.push({ cwd, deferred: { promise, resolve, reject } });
          return promise;
        },
        async getGitCommitDetail(cwd, hash) {
          globalThis.__navTest.commitDetailCalls.push({ cwd, hash });
          return {
            hash,
            subject: 'Fix race condition',
            files: [{ path: 'src/app.ts', additions: 4, deletions: 1 }],
          };
        },
      };`,
    },
  },
);

async function settle() {
  for (let i = 0; i < 6; i++) await fixture.flush();
}

const originalDocument = (globalThis as Record<string, unknown>).Document;
const originalShadowRoot = (globalThis as Record<string, unknown>).ShadowRoot;
Object.defineProperty(globalThis, "Document", {
  configurable: true,
  writable: true,
  value: fixture.window.Document,
});
Object.defineProperty(globalThis, "ShadowRoot", {
  configurable: true,
  writable: true,
  value: fixture.window.ShadowRoot,
});

try {
  await settle();

  // 1. Deferred fetching while inactive
  assert.equal(nav.findFilesCalls.length, 0, "does not fetch files while inactive");
  assert.equal(nav.gitDiffsCalls.length, 0, "does not fetch git diffs while inactive");

  // Activate -> triggers fetch
  fixture.props.active = true;
  await settle();
  assert.equal(nav.findFilesCalls.length, 1);
  assert.equal(nav.gitDiffsCalls.length, 1);
  nav.gitDiffsCalls[0].deferred.resolve({ diffs: [{ id: "working" }], gitRoot: "/repo-1" });
  await settle();

  // 2. Git status uses aria-hidden glyph + .sr-only text (not aria-label on span)
  const statusGlyph = fixture.container.querySelector(".workspace-file-status");
  assert.ok(statusGlyph);
  assert.equal(statusGlyph.getAttribute("aria-hidden"), "true");
  assert.equal(statusGlyph.getAttribute("aria-label"), null);
  assert.equal(statusGlyph.parentElement?.querySelector(".sr-only")?.textContent, ", modified");

  // 3. refreshNonce preserves query filter
  const input = fixture.container.querySelector<HTMLInputElement>("#workspace-file-filter");
  assert.ok(input);
  input.value = "app";
  input.dispatchEvent(new Event("input", { bubbles: true }));
  await settle();
  fixture.props.refreshNonce = 1;
  await settle();
  assert.equal(input.value, "app", "refreshNonce must not wipe filter query");
  assert.equal(nav.findFilesCalls.at(-1)?.query, "app");

  // 4. Stale gitStatus response from old cwd is ignored after rapid cwd switch
  const staleCall = nav.gitDiffsCalls.at(-1)!;
  fixture.props.cwd = "/repo-2";
  await settle();
  const freshCall = nav.gitDiffsCalls.at(-1)!;
  assert.equal(freshCall.cwd, "/repo-2");
  freshCall.deferred.resolve({ diffs: [{ id: "working" }], gitRoot: "/repo-2" });
  await settle();
  // Now resolve the stale /repo-1 call AFTER /repo-2 already settled
  staleCall.deferred.resolve({ diffs: [{ id: "working" }], gitRoot: "/repo-1" });
  await settle();
  const rows = [...fixture.container.querySelectorAll(".workspace-file-row")];
  const appRow = rows.find((r) => r.textContent?.includes("src/app.ts"));
  const readmeRow = rows.find((r) => r.textContent?.includes("README.md"));
  assert.equal(appRow?.querySelector(".workspace-file-status"), null, "stale repo-1 status ignored");
  assert.equal(readmeRow?.querySelector(".sr-only")?.textContent, ", added");

  // 5. Files/History tablist arrow-key navigation, roving tabindex, and role="tabpanel"
  const navTabs = [...fixture.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
  assert.equal(navTabs.length, 2);
  assert.equal(navTabs[0].getAttribute("tabindex"), "0");
  assert.equal(navTabs[1].getAttribute("tabindex"), "-1");
  assert.ok(fixture.container.querySelector('[role="tabpanel"][aria-labelledby="workspace-nav-tab-files"]'));

  navTabs[0].focus();
  navTabs[0].dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true }));
  await settle();
  assert.equal(fixture.document.activeElement, navTabs[1], "ArrowRight focuses History tab");
  assert.equal(navTabs[1].getAttribute("tabindex"), "0");
  assert.equal(navTabs[0].getAttribute("tabindex"), "-1");
  assert.ok(fixture.container.querySelector('[role="tabpanel"][aria-labelledby="workspace-nav-tab-history"]'));

  // Resolve history and select a commit -> focuses commit detail, announces, emits selectedCommit on Open full diff
  assert.equal(nav.gitGraphCalls.length, 1);
  nav.gitGraphCalls[0].deferred.resolve({
    commits: [
      { hash: "abc1234567", shortHash: "abc1234", subject: "Fix race condition", author: "Dev" },
    ],
  });
  await settle();

  const commitBtn = fixture.container.querySelector<HTMLButtonElement>(
    ".workspace-history-table button",
  );
  assert.ok(commitBtn);
  commitBtn.click();
  await settle();

  const detailSection = fixture.container.querySelector<HTMLElement>(".workspace-commit-detail");
  assert.ok(detailSection);
  assert.equal(fixture.document.activeElement, detailSection, "Commit detail receives focus");
  assert.ok(
    nav.announcements.some((a) => a.includes("Fix race condition") && a.includes("1 changed file")),
    "Commit selection is announced",
  );

  const openDiffBtn = [
    ...detailSection.querySelectorAll<HTMLButtonElement>("button"),
  ].find((b) => b.textContent?.trim() === "Open full diff");
  assert.ok(openDiffBtn);
  openDiffBtn.click();
  await settle();
  assert.deepEqual(openedDiffs, ["abc1234567"], "open-diff emits selectedCommit");
} finally {
  fixture.close();
  Object.defineProperty(globalThis, "Document", {
    configurable: true,
    writable: true,
    value: originalDocument,
  });
  Object.defineProperty(globalThis, "ShadowRoot", {
    configurable: true,
    writable: true,
    value: originalShadowRoot,
  });
  delete (globalThis as Record<string, unknown>).__navTest;
}

// Verify WorkspaceShell passes active=(activePane === 'files') and forwards open-diff commit
const shellNavProps: Array<{ active: boolean }> = [];
const shellOpenedDiffs: Array<string | undefined> = [];
(globalThis as Record<string, unknown>).__shellTest = {
  recordActive: (active: boolean) => shellNavProps.push({ active }),
};

const shellFixture = await mountVueComponent(
  "src/vue/components/WorkspaceShell.vue",
  {
    cwd: "/repo-1",
    activePane: "chat",
    "onOpen-diff": (commit?: string) => shellOpenedDiffs.push(commit),
  },
  {
    childStubs: {
      "WorkspaceControls.vue": "export default { render() { return null; } };",
      "WorkspaceNavigator.vue": `import { h, watch } from 'vue';
        export default {
          props: ['cwd', 'active', 'refreshNonce'],
          emits: ['open-file', 'open-diff'],
          setup(props, { emit }) {
            watch(() => props.active, (v) => globalThis.__shellTest.recordActive(Boolean(v)), { immediate: true });
            return () => h('button', { type: 'button', class: 'stub-open-diff', onClick: () => emit('open-diff', 'deadbeef') }, 'diff');
          },
        };`,
    },
  },
);

try {
  await shellFixture.flush();
  assert.deepEqual(shellNavProps, [{ active: false }], "Files navigator starts inactive on Chat pane");
  shellFixture.props.activePane = "files";
  await shellFixture.flush();
  assert.deepEqual(
    shellNavProps,
    [{ active: false }, { active: true }],
    "Files navigator becomes active on Files pane",
  );
  const diffBtn = shellFixture.container.querySelector<HTMLButtonElement>(".stub-open-diff");
  assert.ok(diffBtn);
  diffBtn.click();
  await shellFixture.flush();
  assert.deepEqual(shellOpenedDiffs, ["deadbeef"], "WorkspaceShell forwards open-diff commit");
} finally {
  shellFixture.close();
  delete (globalThis as Record<string, unknown>).__shellTest;
}
console.log("WorkspaceNavigator & WorkspaceShell deferral, stale guard, commit diff, and a11y tests passed");
