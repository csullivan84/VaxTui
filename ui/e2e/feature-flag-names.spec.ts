import { expect, test } from "@playwright/test";
import { createConversationViaAPI } from "./helpers";

// Each control in the Feature flags modal is named by its flag, so
// VoiceOver says which flag a field, checkbox or button belongs to.
test("feature flag controls are named by their flag", async ({ page, request }) => {
  const slug = await createConversationViaAPI(request, "Hello");
  await page.goto(`/c/${slug}`);
  await page.waitForLoadState("domcontentloaded");
  await page.keyboard.press("ControlOrMeta+k");
  const search = page.locator(".command-palette-input");
  await expect(search).toBeVisible();
  await search.fill("feature");
  await page.locator(".command-palette-item").first().click();

  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("textbox", { name: "goal-wait-limit-minutes" })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Save goal-wait-limit-minutes" })).toBeVisible();
  await expect(dialog.getByRole("checkbox", { name: "check-command" })).toBeVisible();
});
