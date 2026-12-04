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

  // A bad value is spoken once and stays in the field's description.
  await field.fill("ten");
  await save.click();
  await expect(field).toHaveAccessibleDescription(/positive number of US dollars/);
  await expect.poll(spoken).toContainEqual(expect.stringContaining("Daily spend limit not saved"));
  await expect(page.getByRole("alert")).toHaveCount(0);

  // Saving with Return keeps focus in the field while the request runs and
  // after it, so VoiceOver stays where the user is.
  let release!: () => void;
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/settings", async (route) => {
    if (route.request().method() === "POST") await held;
    await route.fallback();
  });
  await field.fill("$10");
  await field.press("Enter");
  await expect(save).toHaveAttribute("aria-disabled", "true");
  await expect(field).toBeFocused();
  release();
  await expect
    .poll(spoken)
    .toContain("Daily spend limit set to $10.00. Today: an estimated $0.00 of $10.00.");
  await expect(field).toHaveValue("10");
  await expect(field).toBeFocused();
  await page.unroute("**/settings");

  await field.fill("");
  await save.click();
  await expect
    .poll(spoken)
    .toContain("Daily spend limit removed. Today: an estimated $0.00. No limit.");
});
