// The Herds page shows marks in plain words, refreshes quietly when a mark
// changes (the app has spoken it), and focusing a marked member acknowledges it.
import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

const originalFetch = globalThis.fetch;
const requests: Array<{ url: string; method: string }> = [];
const member = {
  id: "m1",
  herd_id: "fixture-herd",
  terminal_id: "t1",
  conversation_id: null,
  label: "deploy",
  sort_order: 1,
  recipe: { command: "make deploy", cwd: "/src", env: {} },
  desired_state: "open",
  process_state: "running",
  attention_state: "unknown",
  attention_mark: "waiting" as string | undefined,
  command: "make deploy",
  cwd: "/src",
};
const herd = () => ({
  id: "fixture-herd",
  name: "Release",
  lifecycle: "active",
  members: [{ ...member }],
  summary: { total: 1, open: 1, closed: 0, missing: 0, working: 0, needs_user: 0, attention: 1 },
});
globalThis.fetch = async (input, init) => {
  const url = String(input);
  requests.push({ url, method: init?.method ?? "GET" });
  if (url === "/api/herds/fixture-herd") {
    return new Response(JSON.stringify(herd()), {
      headers: { "Content-Type": "application/json" },
    });
  }
  if (url === "/api/herds/fixture-herd/members/m1/acknowledge") {
    return new Response(null, { status: 204 });
  }
  throw new Error(`Unexpected request: ${url}`);
};

const fixture = await mountVueComponent(
  "src/vue/components/HerdsPage.vue",
  { herdId: "fixture-herd", conversations: [] },
  {
    moduleStubs: {
      "primevue/button": `import { h } from 'vue';
        export default { props: ['label'], render() { return h('button', { type: 'button' }, this.label); } };`,
      "../composables/herdAttention": `import { ref, computed } from 'vue';
        const revision = globalThis.__herdRevision = ref(0);
        export function useHerdAttention() { return { revision, items: ref([]), count: computed(() => 0) }; }`,
    },
  },
);
async function settle() {
  for (let i = 0; i < 4; i++) await fixture.flush();
}
const liveRegion = () => fixture.container.querySelector('[role="status"]')?.textContent?.trim();
try {
  await settle();
  const state = fixture.container.querySelector(".herds-member-state")?.textContent?.trim();
  assert.equal(state, "running, waiting for input", "plain words, no raw tokens");
  assert.equal(liveRegion(), "deploy, running, waiting for input");
  assert.match(fixture.container.textContent ?? "", /1 need attention/);

  // A mark changed elsewhere: the page reloads the herd without speaking.
  member.attention_mark = undefined;
  const before = requests.filter((r) => r.url === "/api/herds/fixture-herd").length;
  (globalThis as unknown as { __herdRevision: { value: number } }).__herdRevision.value++;
  await settle();
  assert.equal(requests.filter((r) => r.url === "/api/herds/fixture-herd").length, before + 1);
  assert.equal(
    fixture.container.querySelector(".herds-member-state")?.textContent?.trim(),
    "running",
  );
  assert.equal(
    liveRegion(),
    "deploy, running, waiting for input",
    "the quiet refresh says nothing",
  );

  // Focusing a marked member acknowledges the mark.
  member.attention_mark = "waiting";
  (globalThis as unknown as { __herdRevision: { value: number } }).__herdRevision.value++;
  await settle();
  const focus = [...fixture.container.querySelectorAll("button")].find(
    (b) => b.textContent?.trim() === "Focus",
  );
  assert.ok(focus, "Focus button");
  focus.click();
  await settle();
  assert.deepEqual(
    requests.filter((r) => r.url.endsWith("/acknowledge")),
    [{ url: "/api/herds/fixture-herd/members/m1/acknowledge", method: "POST" }],
  );
} finally {
  fixture.close();
  globalThis.fetch = originalFetch;
}
console.log("Herds page shows marks in words and refreshes quietly");
