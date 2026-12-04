import { expect, test } from "@playwright/test";
import { writeFileSync } from "node:fs";
import {
  captureAnnouncements,
  createConversationViaAPI,
  git,
  initGitRepo,
  withTempDir,
} from "./helpers";

// In the diff viewer, "." and "," move between changes in the default linear
// text view, focusing a row that says which change it is; past the last change
// the next file is named, and a binary file is passed over. The visual diff
// does the same. A text field keeps those keys.
test.use({ viewport: { width: 1280, height: 900 }, isMobile: false, hasTouch: false });

test("change keys move through changes and files in both views, and spare the filter field", async ({
  page,
  request,
}) => {
  const spoken = await captureAnnouncements(page);
  // The file tree, with its filter, is in the sidebar layout.
  await page.addInitScript(() => localStorage.setItem("diff-viewer-layout", "sidebar"));
  await withTempDir("shelley-diff-keys-", async (cwd) => {
    initGitRepo(cwd);
    const lines = ["one", "two", "three", "four", "five", "six", "seven", "eight"];
    writeFileSync(`${cwd}/a.go`, `${lines.join("\n")}\n`);
    writeFileSync(`${cwd}/b.bin`, Buffer.from([0, 1]));
    writeFileSync(`${cwd}/b.txt`, "alpha\nbeta\n");
    git(cwd, "add", ".");
    git(cwd, "commit", "-m", "initial");
    const changed = [...lines];
    changed[1] = "TWO";
    changed.splice(7, 0, "seven-b");
    writeFileSync(`${cwd}/a.go`, `${changed.join("\n")}\n`);
    writeFileSync(`${cwd}/b.bin`, Buffer.from([0, 2]));
    writeFileSync(`${cwd}/b.txt`, "alpha\nbeta\ngamma\n");

    const slug = await createConversationViaAPI(request, "Hello", { cwd });
    await page.goto(`/c/${slug}`);
    const input = page.getByTestId("message-input");
    await expect(input).toBeVisible({ timeout: 30000 });
    await input.press("ControlOrMeta+Shift+D");
    const overlay = page.locator(".diff-viewer-overlay");
    await expect(overlay).toBeVisible();
    const text = overlay.getByRole("region", { name: "Linear diff for a.go" });
    await expect(text).toBeVisible();

    // A dot typed in Filter files stays in the field and moves nothing.
    const filter = overlay.getByRole("textbox", { name: "Filter files" });
    await filter.fill("");
    await filter.pressSequentially("a.go");
    await expect(filter).toHaveValue("a.go");
    await expect(filter).toBeFocused();
    await filter.fill("");

    await text.focus();
    await page.keyboard.press(".");
    await expect(page.locator(":focus")).toHaveAttribute(
      "aria-label",
      /^Change 1 of 2, line 2 changed\. Removed, old line 2: two/,
    );
    await page.keyboard.press(".");
    await expect(page.locator(":focus")).toHaveAttribute(
      "aria-label",
      /^Change 2 of 2, line 8 added\. Added, new line 8: seven-b/,
    );
    await page.keyboard.press(",");
    await expect(page.locator(":focus")).toHaveAttribute("aria-label", /^Change 1 of 2/);
    await page.keyboard.press(".");
    // Past the last change: the next file, by name. A binary file has no
    // changes to show, so the next "." goes on past it.
    await page.keyboard.press(".");
    await expect.poll(async () => (await spoken()).at(-1)).toBe("b.bin, binary file.");
    await page.keyboard.press(".");
    await expect.poll(async () => (await spoken()).at(-1)).toBe("b.txt, text diff.");
    await expect(overlay.getByRole("region", { name: "Linear diff for b.txt" })).toBeFocused();
    await page.keyboard.press(".");
    await expect(page.locator(":focus")).toHaveAttribute(
      "aria-label",
      /^Change 1 of 1, line 3 added\./,
    );
    await page.keyboard.press(".");
    await expect.poll(async () => (await spoken()).at(-1)).toBe("No more changes.");

    // Back past b.txt's only change and the binary file: a.go is named, then
    // "," reaches its last change.
    await page.keyboard.press(",");
    await expect.poll(async () => (await spoken()).at(-1)).toBe("b.bin, binary file.");
    await page.keyboard.press(",");
    await expect.poll(async () => (await spoken()).at(-1)).toBe("a.go, text diff.");
    await expect(overlay.getByRole("region", { name: "Linear diff for a.go" })).toBeFocused();
    await page.keyboard.press(",");
    await expect(page.locator(":focus")).toHaveAttribute("aria-label", /^Change 2 of 2/);

    // The visual diff: the first "." says Change 1, and the walk is the same.
    const editor = overlay.locator(".monaco-diff-editor");
    // Wait for the diff itself, which Monaco computes after the file loads.
    const diffShown = (path: string) =>
      expect(overlay.getByRole("textbox", { name: `After, ${path}` })).toBeAttached();
    const lastSaid = (said: string) => expect.poll(async () => (await spoken()).at(-1)).toBe(said);
    await overlay
      .getByRole("button", { name: /^Visual( diff)?$/ })
      .first()
      .click();
    await expect(editor).toBeVisible({ timeout: 15000 });
    await diffShown("a.go");
    await expect(editor.locator(".line-insert").first()).toBeAttached();
    await page.keyboard.press(".");
    await lastSaid("Change 1 of 2, line 2 changed, a.go.");
    await page.keyboard.press(".");
    await lastSaid("Change 2 of 2, line 8 added, a.go.");
    await page.keyboard.press(".");
    await lastSaid("b.bin, binary file.");
    await page.keyboard.press(".");
    await lastSaid("b.txt, visual diff.");
    await diffShown("b.txt");
    await expect(editor.locator(".line-insert").first()).toBeAttached();
    // Backwards: each file is entered at its last change.
    await page.keyboard.press(",");
    await lastSaid("Change 1 of 1, line 3 added, b.txt.");
    await page.keyboard.press(",");
    await lastSaid("b.bin, binary file.");
    await page.keyboard.press(",");
    await lastSaid("a.go, visual diff.");
    await diffShown("a.go");
    await expect(editor.locator(".line-insert").first()).toBeAttached();
    await page.keyboard.press(",");
    await lastSaid("Change 2 of 2, line 8 added, a.go.");

    // Back to the text view, the keys start over at the file's first change.
    await overlay
      .getByRole("button", { name: /^Text( diff)?$/ })
      .first()
      .click();
    const textA = overlay.getByRole("region", { name: "Linear diff for a.go" });
    await expect(textA).toBeVisible();
    await page.keyboard.press(".");
    await expect(page.locator(":focus")).toHaveAttribute("aria-label", /^Change 1 of 2/);
  });
});
