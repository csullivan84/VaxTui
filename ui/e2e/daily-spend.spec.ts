import { expect, test } from "@playwright/test";
import { captureAnnouncements } from "./helpers";

// The daily spend limit in Manage Models, against the real server: a bad
// value is refused out loud, and saving says the limit with today's estimate.
// The limit is cleared again at the end, since the setting is server-wide.
test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

test("daily spend limit is saved, spoken and cleared", async ({ page }) => {
  const spoken = await captureAnnouncements(page);
  await page.goto("/new");
  await page.locator(".model-picker.p-select").click();
  await page.locator(".model-picker-panel").getByRole("button", { name: "Manage models…" }).click();

  await expect(page.getByRole("heading", { name: "Daily spend", exact: true })).toBeVisible();
  const field = page.getByRole("textbox", { name: "Daily spend limit in US dollars" });
  await expect(field).toHaveAccessibleDescription(/Today: an estimated \$0\.00\. No limit\./);
  await expect(field).toHaveAccessibleDescription(/estimate from models\.dev prices/);
  const save = page.getByRole("button", { name: "Save limit" });

  await field.fill("ten");
  await save.click();
  await expect(page.getByRole("alert")).toContainText("positive number of US dollars");
  await expect.poll(spoken).toContainEqual(expect.stringContaining("Daily spend limit not saved"));

  await field.fill("$10");
  await save.click();
  await expect
    .poll(spoken)
    .toContain("Daily spend limit set to $10.00. Today: an estimated $0.00 of $10.00.");
  await expect(field).toHaveValue("10");

  await field.fill("");
  await save.click();
  await expect
    .poll(spoken)
    .toContain("Daily spend limit removed. Today: an estimated $0.00. No limit.");
});
