import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test, type Page, type Route } from "@playwright/test";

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
  await page.goto("/new");
  await page.locator(".model-picker.p-select").click();
  await page.locator(".model-picker-panel").getByRole("button", { name: "Manage models…" }).click();

  const dialog = page.getByRole("dialog", { name: "Manage Models" });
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
    await panel.getByRole("button", { name: "Create", exact: true }).click({ force: true });
    expect(create.calls()).toBe(1);

    create.release();
    await expect(name).toHaveCount(0);
    expect(create.calls()).toBe(1);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
