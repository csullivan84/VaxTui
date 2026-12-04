import { expect, test } from "@playwright/test";
import { captureAnnouncements, createConversationViaAPIWithDetails } from "./helpers";

test("a followed citation link opens the cited chat in place, focuses the message and says so", async ({
  page,
  request,
}) => {
  const cited = await createConversationViaAPIWithDetails(request, "echo: the cited answer");
  const response = await request.get(`/api/conversation/${cited.conversationId}`);
  expect(response.ok()).toBeTruthy();
  const { messages } = (await response.json()) as {
    messages: { message_id: string; type: string }[];
  };
  const target = messages.find((m) => m.type === "agent");
  expect(target).toBeTruthy();
  const citing = await createConversationViaAPIWithDetails(
    request,
    `echo: See [↗](/c/${cited.slug}?message_id=${target!.message_id})`,
  );

  const spoken = await captureAnnouncements(page);
  await page.goto(`/c/${citing.slug}`);
  const link = page.getByRole("link", {
    name: `Open supporting message in ${cited.slug.replaceAll("-", " ")}`,
    exact: true,
  });
  await link.focus();
  await page.evaluate(() => ((window as Window & { samePage?: boolean }).samePage = true));
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(new RegExp(`/c/${cited.slug}\\?message_id=${target!.message_id}$`));
  await expect(page.locator(`[data-message-id="${target!.message_id}"]`)).toBeFocused();
  await expect.poll(spoken).toContain("Showing the linked message.");
  // In place: the page was not reloaded.
  expect(await page.evaluate(() => (window as Window & { samePage?: boolean }).samePage)).toBe(
    true,
  );
});
