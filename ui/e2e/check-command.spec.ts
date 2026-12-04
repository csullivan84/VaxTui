import { expect, test } from "@playwright/test";
import {
  captureAnnouncements,
  createConversationViaAPIWithDetails,
  setPageFeatureFlag,
} from "./helpers";

// /check (feature flag check-command): VoiceOver hears that the check
// started, then the second reader's first line when its row arrives, and
// not again when the conversation loads later.

test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

const headers = { "Content-Type": "application/json", "X-Shelley-Request": "1" };

test("/check is spoken as it starts and as its reply arrives, never on load", async ({
  page,
  request,
}) => {
  // The server reads the flag from its database; no other spec uses it.
  await request.post("/feature-flags", { headers, data: { name: "check-command", value: true } });
  try {
    const { slug } = await createConversationViaAPIWithDetails(request, "echo: the total is 42");
    await setPageFeatureFlag(page, "check-command", true);
    const spoken = await captureAnnouncements(page);
    await page.goto(`/c/${slug}`);
    const input = page.getByTestId("message-input");
    await expect(input).toBeEnabled({ timeout: 30000 });

    await input.fill("/ch");
    await expect(page.getByRole("option", { name: /\/check/ })).toBeVisible();
    await input.fill("/check");
    await input.press("Enter");
    await expect.poll(spoken).toContain("Checking the last answer.");
    await expect.poll(spoken).toContain("Check: the predictable reader found nothing to compare.");
    const row = page.getByTestId("message-check");
    await expect(row).toContainText("Check: the predictable reader found nothing to compare.");
    await expect(row.getByRole("heading", { name: "Second reader" })).toBeAttached();

    await page.reload();
    await expect(page.getByTestId("message-check")).toBeVisible({ timeout: 30000 });
    await expect(input).toBeEnabled({ timeout: 30000 });
    expect(await spoken()).not.toContain("Check: the predictable reader found nothing to compare.");
  } finally {
    await request.delete("/feature-flags", { headers, data: { name: "check-command" } });
  }
});

test("/check is not offered while its flag is off", async ({ page, request }) => {
  const { slug } = await createConversationViaAPIWithDetails(request, "echo: no check seed");
  await setPageFeatureFlag(page, "check-command", false);
  await page.goto(`/c/${slug}`);
  const input = page.getByTestId("message-input");
  await expect(input).toBeEnabled({ timeout: 30000 });
  await input.fill("/ch");
  await expect(page.getByRole("option", { name: /\/check/ })).toHaveCount(0);
});
