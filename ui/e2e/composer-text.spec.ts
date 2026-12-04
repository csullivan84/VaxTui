import { expect, test, type Browser, type Page } from "@playwright/test";
import { captureAnnouncements, createConversationViaAPIWithDetails } from "./helpers";

// What's typed into a started conversation's composer is saved on the server,
// so it follows the user to their other devices, and sending it clears it
// there. A screen reader user in the other composer hears the change.

test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

const UPDATED_ELSEWHERE = "Message box updated from another tab or device.";

async function openOn(page: Page, slug: string) {
  await page.goto(`/c/${slug}`);
  const input = page.getByTestId("message-input");
  await expect(input).toBeVisible({ timeout: 30000 });
  await expect(input).toBeEnabled({ timeout: 30000 });
  return input;
}

// Another device: its own browser storage, so no shared localStorage mirror.
async function otherDevice(browser: Browser, baseURL: string | undefined) {
  const context = await browser.newContext({ baseURL });
  return { context, page: await context.newPage() };
}

test("composer text follows the user to another device, and a send clears it there", async ({
  page,
  browser,
  baseURL,
  request,
}) => {
  const { slug, conversationId } = await createConversationViaAPIWithDetails(
    request,
    "echo: composer text seed",
  );
  const heard = await captureAnnouncements(page);
  const laptop = await openOn(page, slug);
  const other = await otherDevice(browser, baseURL);
  const spoken = await captureAnnouncements(other.page);
  const phone = await openOn(other.page, slug);
  await phone.focus();

  await laptop.fill("echo: carried over");
  await expect(phone).toHaveValue("echo: carried over", { timeout: 15000 });
  await expect.poll(spoken).toContain(UPDATED_ELSEWHERE);
  const saved = await (await request.get(`/api/conversation/${conversationId}`)).json();
  expect(saved.conversation?.draft ?? saved.draft).toBe("echo: carried over");

  await page.getByTestId("send-button").click();
  await expect(laptop).toHaveValue("");
  await expect(phone).toHaveValue("", { timeout: 15000 });
  // The laptop's own typing and send are no news to it.
  expect(await heard()).not.toContain(UPDATED_ELSEWHERE);
  await other.context.close();
});

test("a queue that fails puts the text back and says so", async ({ page, request }) => {
  const spoken = await captureAnnouncements(page);
  const { slug } = await createConversationViaAPIWithDetails(request, "echo: queue seed");
  const input = await openOn(page, slug);
  await input.fill("delay: 60");
  await page.getByTestId("send-button").click();
  await expect(page.getByTestId("agent-thinking")).toBeVisible({ timeout: 30000 });

  await page.route("**/api/conversation/*/chat", async (route) => {
    const body = route.request().postDataJSON() as { queue?: boolean } | null;
    if (body?.queue) await route.fulfill({ status: 500, body: "queue refused" });
    else await route.fallback();
  });
  await input.fill("queued then refused");
  await input.press("Alt+Enter");
  await expect(input).toHaveValue("queued then refused");
  await expect.poll(spoken).toContain("Not sent. Your message is back in the message box.");
});

test("a goal action from the command palette leaves the composer's text alone", async ({
  page,
  request,
}) => {
  const { slug, conversationId } = await createConversationViaAPIWithDetails(
    request,
    "echo: palette goal seed",
  );
  const input = await openOn(page, slug);
  const savedDraft = async () => {
    const body = await (await request.get(`/api/conversation/${conversationId}`)).json();
    return body.conversation?.draft ?? body.draft;
  };
  await input.fill("half-written reply");
  await expect.poll(savedDraft, { timeout: 15000 }).toBe("half-written reply");

  const goalSent = page.waitForResponse(
    (res) =>
      res.url().includes(`/api/conversation/${conversationId}/chat`) &&
      res.request().method() === "POST",
  );
  await page.keyboard.press("ControlOrMeta+k");
  await page.locator(".command-palette-input").fill("Goal status");
  await page.locator(".command-palette-item", { hasText: "Goal status" }).first().click();
  expect((await goalSent).ok()).toBe(true);

  await expect(input).toHaveValue("half-written reply");
  // Give a wrong clear time to land before checking the server's copy.
  await page.waitForTimeout(1500);
  expect(await savedDraft()).toBe("half-written reply");
  await expect(input).toHaveValue("half-written reply");
});
