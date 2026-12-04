import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

// Two projects, each with its own colliding skill name.
const catalogs: Record<string, unknown> = {
  "/repo-a": {
    skills: [
      { name: "alpha", source_path: "/a/one/SKILL.md", shadowed_sources: ["/a/two/SKILL.md"] },
    ],
  },
  "/repo-b": {
    skills: [
      { name: "beta", source_path: "/b/one/SKILL.md", shadowed_sources: ["/b/two/SKILL.md"] },
      { name: "gamma", source_path: "/b/three/SKILL.md", shadowed_sources: ["/b/four/SKILL.md"] },
    ],
  },
};
const originalFetch = globalThis.fetch;
globalThis.fetch = async (input) => {
  const url = new URL(String(input), "http://localhost");
  const catalog = catalogs[url.searchParams.get("cwd") ?? ""];
  if (url.pathname !== "/api/skills" || !catalog) throw new Error(`Unexpected request: ${url}`);
  return new Response(JSON.stringify(catalog), { headers: { "Content-Type": "application/json" } });
};

const fixture = await mountVueComponent(
  "src/vue/components/SkillSourceNotice.vue",
  { cwd: "/repo-a", conversationId: null },
  { moduleStubs: { "primevue/popover": "export default { render() { return null; } };" } },
);
const spoken: string[] = [];
fixture.window.addEventListener("shelley:a11y-announce", (event) => {
  spoken.push((event as CustomEvent<{ text: string }>).detail.text);
});

async function showProject(cwd: string) {
  fixture.props.cwd = cwd;
  for (let i = 0; i < 4; i++) await fixture.flush();
}

try {
  // The first project was spoken before the listener was attached; start from B.
  await showProject("/repo-b");
  assert.deepEqual(spoken, ["2 skill names have multiple sources"]);
  await showProject("/repo-a");
  await showProject("/repo-b");
  await showProject("/repo-a");
  assert.deepEqual(
    spoken,
    ["2 skill names have multiple sources"],
    "moving between projects does not re-speak a set of colliding names already heard",
  );
  console.log("✓ the skill source notice speaks each set of colliding names once");
} finally {
  fixture.close();
  globalThis.fetch = originalFetch;
}
