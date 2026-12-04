import { test, expect } from "@playwright/test";
import { writeFileSync } from "node:fs";
import { createConversationViaAPI, git, initGitRepo, withTempDir } from "./helpers";

test.describe("Diff viewer renames", () => {
  test("a renamed file says where it came from in the file select and the tree", async ({
    page,
    request,
  }) => {
    await page.setViewportSize({ width: 1280, height: 900 });

    await withTempDir("shelley-diff-rename-", async (cwd) => {
      initGitRepo(cwd);
      writeFileSync(`${cwd}/old-name.txt`, "one\ntwo\nthree\nfour\nfive\n");
      git(cwd, "add", "old-name.txt");
      git(cwd, "commit", "-m", "initial");
      git(cwd, "mv", "old-name.txt", "new-name.txt");
      git(cwd, "commit", "-m", "rename the file");

      const slug = await createConversationViaAPI(request, "Hello", { cwd });
      await page.goto(`/c/${slug}`);
      await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });
      await page.locator(".chat-overflow-menu-wrapper .btn-icon").click();
      await page.locator(".overflow-menu-item", { hasText: /diffs/i }).click();

      const overlay = page.locator(".diff-viewer-overlay");
      await expect(overlay).toBeVisible();
      const option = overlay
        .locator("select.diff-viewer-select")
        .first()
        .locator('option[value="new-name.txt"]');
      await expect(option).toHaveText(/new-name\.txt, renamed from old-name\.txt/);
      await expect(
        overlay.locator('.diff-tree-status[aria-label="Renamed from old-name.txt"]'),
      ).toHaveText("R");
    });
  });
});
