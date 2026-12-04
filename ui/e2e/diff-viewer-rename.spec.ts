import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import { writeFileSync } from "node:fs";
import { createConversationViaAPI, git, initGitRepo, withTempDir } from "./helpers";

// Opens the diff viewer on a commit that renames old-name.txt to new-name.txt.
async function openRenameDiff(page: Page, request: APIRequestContext, cwd: string) {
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
  return overlay;
}

test.describe("Diff viewer renames", () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
  });

  test("the file select says where a renamed file came from", async ({ page, request }) => {
    await withTempDir("shelley-diff-rename-", async (cwd) => {
      const overlay = await openRenameDiff(page, request, cwd);
      const option = overlay
        .locator("select.diff-viewer-select")
        .first()
        .locator('option[value="new-name.txt"]');
      await expect(option).toHaveText(/new-name\.txt, renamed from old-name\.txt/);
    });
  });

  test("the linear diff says where a renamed file came from", async ({ page, request }) => {
    await withTempDir("shelley-diff-rename-text-", async (cwd) => {
      const overlay = await openRenameDiff(page, request, cwd);
      // The commit message opens first; the renamed file is next.
      await overlay.locator("select.diff-viewer-select").first().selectOption("new-name.txt");
      await expect(
        overlay.getByRole("region", {
          name: "Linear diff for new-name.txt, renamed from old-name.txt",
        }),
      ).toBeVisible();
    });
  });

  test("the file tree names a renamed file with where it came from", async ({ page, request }) => {
    // The file tree lives in the sidebar layout.
    await page.addInitScript(() => localStorage.setItem("diff-viewer-layout", "sidebar"));
    await withTempDir("shelley-diff-rename-tree-", async (cwd) => {
      const overlay = await openRenameDiff(page, request, cwd);
      await expect(
        overlay.getByRole("treeitem", { name: "new-name.txt Renamed from old-name.txt" }),
      ).toBeVisible();
    });
  });
});
