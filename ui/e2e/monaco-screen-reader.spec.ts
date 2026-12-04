import { expect, test, type Page } from "@playwright/test";
import { writeFileSync } from "node:fs";
import { join } from "node:path";
import {
  captureAnnouncements,
  createConversationViaAPI,
  git,
  initGitRepo,
  withTempDir,
} from "./helpers";

// Monaco cannot detect VoiceOver in a browser, so its screen-reader mode
// follows VaxTui's screen reader mode (on unless turned off), live.
test.use({ viewport: { width: 1280, height: 900 }, isMobile: false, hasTouch: false });

/** Monaco's accessibilitySupport for each live editor: 0 auto, 1 off, 2 on.
 *  Imports the page's own Monaco module, so the editors are the app's. */
async function monacoAccessibility(page: Page, kind: "editor" | "diff") {
  return page.evaluate(async (kind) => {
    const url = performance
      .getEntriesByType("resource")
      .map((entry) => entry.name)
      .find((name) => /\/monaco[^/]*\.js(\?|$)/.test(name) && !/worker/i.test(name));
    if (!url) throw new Error("Monaco is not loaded");
    const m = await import(/* @vite-ignore */ url);
    const option = m.editor.EditorOption.accessibilitySupport;
    if (kind === "diff") {
      return m.editor
        .getDiffEditors()
        .map(
          (d: { getModifiedEditor(): { getOption(o: number): number } }) =>
            d.getModifiedEditor().getOption(option) as number,
        );
    }
    return m.editor
      .getEditors()
      .map((e: { getOption(o: number): number }) => e.getOption(option) as number);
  }, kind);
}

test("the Workbench editor follows screen reader mode and names its file", async ({
  page,
  request,
}) => {
  await withTempDir("shelley-monaco-sr-", async (cwd) => {
    writeFileSync(join(cwd, "notes.txt"), "first line\nsecond line\n");
    const slug = await createConversationViaAPI(request, "Hello", { cwd });
    await page.goto(`/c/${slug}`);
    await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });
    await page.keyboard.press("ControlOrMeta+p");
    const finderInput = page.locator(".grp-filter");
    // A path query reaches outside the suite's workspace.
    await finderInput.fill(join(cwd, "notes"));
    await expect(page.locator(".grp-row")).toHaveCount(1);
    await expect(page.locator(".grp-row").first()).toContainText("notes.txt");
    await finderInput.press("Enter");
    const editor = page.getByRole("region", { name: "File editor" });
    await expect(editor.locator(".view-line", { hasText: "first line" }).first()).toBeVisible({
      timeout: 15000,
    });
    await expect(editor.getByRole("textbox", { name: /^Editing .*notes\.txt$/ })).toBeAttached();
    await expect.poll(() => monacoAccessibility(page, "editor")).toEqual([2]);

    // Turning screen reader mode off reaches the open editor.
    await page.keyboard.press("ControlOrMeta+k");
    const palette = page.locator(".command-palette-input");
    await palette.fill("disable screen reader");
    await palette.press("Enter");
    await expect(palette).toBeHidden();
    await expect.poll(() => monacoAccessibility(page, "editor")).toEqual([0]);
  });
});

test("the visual diff reads with screen-reader mode, and its change keys speak", async ({
  page,
  request,
}) => {
  const spoken = await captureAnnouncements(page);
  await withTempDir("shelley-monaco-diff-", async (cwd) => {
    initGitRepo(cwd);
    const lines = ["one", "two", "three", "four", "five", "six", "seven", "eight"];
    writeFileSync(`${cwd}/a.go`, `${lines.join("\n")}\n`);
    git(cwd, "add", ".");
    git(cwd, "commit", "-m", "initial");
    const changed = [...lines];
    changed[1] = "TWO";
    changed.splice(7, 0, "seven-b");
    writeFileSync(`${cwd}/a.go`, `${changed.join("\n")}\n`);

    const slug = await createConversationViaAPI(request, "Hello", { cwd });
    await page.goto(`/c/${slug}`);
    const input = page.getByTestId("message-input");
    await expect(input).toBeVisible({ timeout: 30000 });
    await input.press("ControlOrMeta+Shift+D");
    const overlay = page.locator(".diff-viewer-overlay");
    await overlay.getByRole("button", { name: /^Visual( diff)?$/ }).first().click();
    await expect(overlay.locator(".monaco-diff-editor")).toBeVisible({ timeout: 15000 });
    await expect(overlay.getByRole("textbox", { name: "After, a.go" })).toBeAttached();
    await expect.poll(() => monacoAccessibility(page, "diff")).toEqual([2]);

    // The first change is shown on open; "." says it, then goes to the next.
    await page.keyboard.press(".");
    await expect
      .poll(async () => (await spoken()).at(-1))
      .toBe("Change 1 of 2, line 2 changed, a.go.");
    await page.keyboard.press(".");
    await expect
      .poll(async () => (await spoken()).at(-1))
      .toBe("Change 2 of 2, line 8 added, a.go.");
    await page.keyboard.press(",");
    await expect
      .poll(async () => (await spoken()).at(-1))
      .toBe("Change 1 of 2, line 2 changed, a.go.");
  });
});
