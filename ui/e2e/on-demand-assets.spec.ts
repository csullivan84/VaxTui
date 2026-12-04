import { test, expect, devices, type Page } from "@playwright/test";
import { writeFileSync } from "node:fs";
import {
  captureAnnouncements,
  createConversationViaAPI,
  git,
  initGitRepo,
  withTempDir,
} from "./helpers";

// The 12-02 changes, in a desktop browser: Monaco, its stylesheet and codicon
// font, the highlighting workers and the KaTeX and primeicons fonts load on
// demand from hashed /assets/ files (upstream 944f6203), and the goal palette
// entries and announcements. A page that loads must log no console error and
// fail no /assets/ request.
test.use({
  viewport: { width: 1280, height: 900 },
  isMobile: false,
  hasTouch: false,
  deviceScaleFactor: 1,
  userAgent: devices["Desktop Chrome"].userAgent,
});

// watchPage collects console errors, page errors and failed or non-2xx
// /assets/ requests.
function watchPage(page: Page): string[] {
  const problems: string[] = [];
  page.on("console", (message) => {
    if (message.type() === "error") problems.push(`console: ${message.text()}`);
  });
  page.on("pageerror", (error) => problems.push(`page error: ${error.message}`));
  page.on("requestfailed", (request) => {
    if (request.url().includes("/assets/")) {
      problems.push(`failed: ${request.url()} ${request.failure()?.errorText ?? ""}`);
    }
  });
  page.on("response", (response) => {
    if (response.url().includes("/assets/") && response.status() >= 400) {
      problems.push(`${response.status()}: ${response.url()}`);
    }
  });
  return problems;
}

// fontFaces loads family's font (the page's own @font-face) and returns how
// many faces loaded; 0 means its file is missing or unreadable.
function fontFaces(page: Page, family: string): Promise<number> {
  return page.evaluate(async (f) => {
    await document.fonts.ready;
    const faces = await document.fonts.load(`16px "${f}"`);
    return faces.filter((face) => face.status === "loaded").length;
  }, family);
}

test.describe("On-demand assets (desktop)", () => {
  test("code highlighting, KaTeX and primeicons load with no errors", async ({ page, request }) => {
    const problems = watchPage(page);
    await page.goto("/new");
    await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });

    const markdown = ["```go", "func answer() int { return 42 }", "```", "", "$$x^2 + 1$$"].join(
      "\n",
    );
    const slug = await createConversationViaAPI(request, `markdown: ${markdown}`);
    await page.goto(`/c/${slug}`);
    const agent = page.locator(".message-agent").last();
    const fence = agent.locator("pre > code.language-go");
    await expect(fence).toBeVisible({ timeout: 30000 });
    await expect(fence.locator(".shelley-code-token").first()).toBeAttached({ timeout: 30000 });
    await expect(agent.locator(".katex").first()).toBeVisible();

    expect(await fontFaces(page, "KaTeX_Main")).toBeGreaterThan(0);
    // The overflow menu's icons use primeicons.
    await page.getByRole("button", { name: "More options" }).click();
    await expect(page.locator(".chat-overflow-popover .pi").first()).toBeVisible();
    expect(await fontFaces(page, "primeicons")).toBeGreaterThan(0);
    expect(problems).toEqual([]);
  });

  test("the visual diff opens Monaco with its codicon font", async ({ page, request }) => {
    const problems = watchPage(page);
    await withTempDir("shelley-assets-diff-", async (cwd) => {
      initGitRepo(cwd);
      writeFileSync(`${cwd}/story.txt`, "before\n");
      git(cwd, "add", "story.txt");
      git(cwd, "commit", "-m", "initial story");
      writeFileSync(`${cwd}/story.txt`, "after\n");
      git(cwd, "add", "story.txt");
      git(cwd, "commit", "-m", "update story");

      const slug = await createConversationViaAPI(request, "Hello", { cwd });
      await page.goto(`/c/${slug}`);
      await page.getByRole("button", { name: "More options" }).click();
      await page.locator(".overflow-menu-item", { hasText: /diffs/i }).click();
      const overlay = page.locator(".diff-viewer-overlay");
      await expect(overlay).toBeVisible();
      const fileSelect = overlay.locator("select.diff-viewer-select").first();
      await expect(fileSelect.locator('option[value="story.txt"]')).toHaveCount(1, {
        timeout: 15000,
      });
      await fileSelect.selectOption("story.txt");
      // Diffs open as linear text; Monaco loads when the visual diff is asked for.
      await overlay.getByRole("button", { name: /^Visual( diff)?$/ }).click();
      await expect(
        overlay.locator(".diff-viewer-editor .monaco-editor").filter({ visible: true }).first(),
      ).toBeVisible({
        timeout: 30000,
      });
      expect(await fontFaces(page, "codicon")).toBeGreaterThan(0);
    });
    expect(problems).toEqual([]);
  });

  test("the palette's goal entries, and a goal's announcements", async ({ page, request }) => {
    const problems = watchPage(page);
    const spoken = await captureAnnouncements(page);
    const slug = await createConversationViaAPI(request, "echo: ready");
    await page.goto(`/c/${slug}`);
    const input = page.getByTestId("message-input");
    await expect(input).toBeVisible({ timeout: 30000 });

    await input.fill("goal_done: the tests pass");
    await page.keyboard.press("ControlOrMeta+k");
    const palette = page.locator(".command-palette-input");
    await expect(palette).toBeFocused();
    await palette.fill("goal");
    const items = page.locator(".command-palette-item");
    await expect(items.filter({ hasText: "Goal status" })).toHaveCount(1);
    await items.filter({ hasText: "Set a goal" }).click();
    await expect(input).toHaveValue("/goal goal_done: the tests pass");

    // The predictable model claims the goal at once; its reviewer accepts.
    await input.press("Enter");
    const accepted = "Goal accepted: the reviewer confirmed it is met.";
    await expect.poll(spoken, { timeout: 30000 }).toContain(accepted);
    const said = await spoken();
    const checking = said.findIndex((text) => text.startsWith("Checking the work"));
    if (checking !== -1) expect(checking).toBeLessThan(said.indexOf(accepted));
    expect(problems).toEqual([]);
  });
});
