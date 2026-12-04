import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test, type Page, type Route } from "@playwright/test";
import { openManageModels } from "./helpers";

// A control that its own action makes busy stays focused (v-aria-disabled):
// `disabled` on the focused control would drop VoiceOver focus to the page
// body. While busy it says aria-disabled and ignores another press.
test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

async function hold(page: Page, url: string) {
  let release!: () => void;
  const released = new Promise<void>((resolve) => (release = resolve));
  let calls = 0;
  await page.route(url, async (route: Route) => {
    calls++;
    await released;
    await route.continue();
  });
  return { release, calls: () => calls };
}

const focusIsOnBody = (page: Page) => page.evaluate(() => document.activeElement === document.body);

test("a busy button keeps focus and ignores a second press", async ({ page }) => {
  const refresh = await hold(page, "**/api/models/refresh");
  const dialog = await openManageModels(page);
  const button = dialog.getByRole("button", { name: "Refresh", exact: true });
  await button.focus();
  await page.keyboard.press("Enter");

  const busy = dialog.getByRole("button", { name: "Refreshing...", exact: true });
  await expect(busy).toHaveAttribute("aria-disabled", "true");
  await expect(busy).toBeFocused();
  expect(await focusIsOnBody(page)).toBe(false);
  await page.keyboard.press("Enter");
  await page.keyboard.press("Space");
  expect(refresh.calls()).toBe(1);

  refresh.release();
  await expect(button).not.toHaveAttribute("aria-disabled");
  await expect(button).toBeFocused();
  expect(refresh.calls()).toBe(1);
});

test("a text field that submits stays focused and read-only while busy", async ({ page }) => {
  // No transitions, so a hover colour would show at once.
  await page.emulateMedia({ reducedMotion: "reduce" });
  const dir = mkdtempSync(path.join(tmpdir(), "busy-focus-"));
  try {
    const create = await hold(page, "**/api/create-directory");
    await page.goto("/new");
    await page.locator(".status-field-cwd .status-chip").click();
    const panel = page.locator(".modal.directory-picker-modal");
    await panel.locator(".directory-picker-input").fill(`${dir}/`);
    await expect(panel.locator(".directory-picker-current-path")).toContainText(path.basename(dir));
    await panel.locator(".modal-footer").getByRole("button", { name: "New Folder" }).click();

    const name = panel.locator(".directory-picker-create-input");
    await name.fill("made");
    await name.press("Enter");

    await expect(name).toHaveAttribute("aria-disabled", "true");
    await expect(name).toHaveJSProperty("readOnly", true);
    await expect(name).toBeFocused();
    await name.press("Enter");
    const createButton = panel.getByRole("button", { name: "Create", exact: true });
    // A busy button keeps its unavailable look under the pointer: no hover colour.
    const background = () => createButton.evaluate((el) => getComputedStyle(el).backgroundColor);
    const idle = await background();
    await createButton.hover();
    expect(await background()).toBe(idle);
    await createButton.click({ force: true });
    expect(create.calls()).toBe(1);
    // Escape does not drop create mode while the folder is being made.
    await name.press("Escape");
    await expect(name).toBeVisible();
    await expect(name).toBeFocused();

    create.release();
    await expect(name).toHaveCount(0);
    expect(create.calls()).toBe(1);
    // The picker moves into the new folder and focus lands on its path.
    const pathField = panel.getByRole("textbox", { name: "Directory path" });
    await expect(pathField).toBeFocused();
    await expect(pathField).toHaveValue(`${dir}/made/`);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("cancelling a new folder returns focus to New Folder", async ({ page }) => {
  const dir = mkdtempSync(path.join(tmpdir(), "busy-focus-"));
  try {
    await page.goto("/new");
    await page.locator(".status-field-cwd .status-chip").click();
    const panel = page.locator(".modal.directory-picker-modal");
    await panel.locator(".directory-picker-input").fill(`${dir}/`);
    await expect(panel.locator(".directory-picker-current-path")).toContainText(path.basename(dir));
    const newFolder = panel.locator(".modal-footer").getByRole("button", { name: "New Folder" });

    await newFolder.click();
    const name = panel.locator(".directory-picker-create-input");
    await expect(name).toBeFocused();
    await name.press("Escape");
    await expect(name).toHaveCount(0);
    await expect(panel).toBeVisible();
    await expect(newFolder).toBeFocused();

    await newFolder.click();
    await expect(name).toBeFocused();
    await panel.getByRole("button", { name: "Cancel", exact: true }).first().click();
    await expect(name).toHaveCount(0);
    await expect(newFolder).toBeFocused();
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
