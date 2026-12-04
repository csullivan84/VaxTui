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
// the next file is named. A text field keeps those keys.
test.use({ viewport: { width: 1280, height: 900 }, isMobile: false, hasTouch: false });

test("change keys move through changes and files, and spare the filter field", async ({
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
    writeFileSync(`${cwd}/b.txt`, "alpha\nbeta\n");
    git(cwd, "add", ".");
    git(cwd, "commit", "-m", "initial");
    const changed = [...lines];
    changed[1] = "TWO";
    changed.splice(7, 0, "seven-b");
    writeFileSync(`${cwd}/a.go`, `${changed.join("\n")}\n`);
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
    // Past the last change: the next file, by name.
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

    // Back past b.txt's only change: a.go is named, then "," reaches its last change.
    await page.keyboard.press(",");
    await expect.poll(async () => (await spoken()).at(-1)).toBe("a.go, text diff.");
    await expect(overlay.getByRole("region", { name: "Linear diff for a.go" })).toBeFocused();
    await page.keyboard.press(",");
    await expect(page.locator(":focus")).toHaveAttribute("aria-label", /^Change 2 of 2/);
  });
});
