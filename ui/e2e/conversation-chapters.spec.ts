import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { createConversationViaAPIWithDetails, setPageFeatureFlag } from "./helpers";

// Chapters come from a background model call, so these specs serve the two
// chapter routes themselves.

test.use({
  viewport: { width: 1280, height: 720 },
  isMobile: false,
  hasTouch: false,
});

async function firstUserMessageId(request: APIRequestContext, conversationId: string) {
  const response = await request.get(`/api/conversation/${conversationId}`);
  expect(response.ok()).toBeTruthy();
  const { messages } = await response.json();
  return messages.find((message: { type: string }) => message.type === "user").message_id as string;
}

function countChapterRequests(page: Page) {
  let count = 0;
  page.on("request", (request) => {
    if (/\/api\/conversations?\/[^?]*themes/.test(request.url())) count++;
  });
  return () => count;
}

test("with chapters off, nothing asks for them", async ({ page, request }) => {
  const { slug } = await createConversationViaAPIWithDetails(request, "echo: chapters stay off");
  await setPageFeatureFlag(page, "conversation-chapters", false);
  const chapterRequests = countChapterRequests(page);
  await page.goto(`/c/${slug}`);
  await expect(page.getByTestId("message").first()).toBeVisible();
  await page.getByRole("button", { name: "Conversation table of contents", exact: true }).click();
  await expect(page.locator(".toc-entry-user").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Search conversations..." }).click();
  await page.getByTestId("conversation-query-editor").fill("chapters");
  await expect(page.getByRole("button", { name: "Chapters", exact: true })).toHaveCount(0);
  await expect(page.locator(".toc-entry-chapter")).toHaveCount(0);
  expect(chapterRequests()).toBe(0);
});

test("a chapter is a heading in the transcript and a Jump to entry that lands on it", async ({
  page,
  request,
}) => {
  const { slug, conversationId } = await createConversationViaAPIWithDetails(
    request,
    "echo: water the basil",
  );
  const anchor = await firstUserMessageId(request, conversationId);
  let title = "Basil care";
  await page.route(`**/api/conversation/${conversationId}/themes`, (route) =>
    route.fulfill({
      json: { chapters: [{ title, message_id: anchor }], through_message_id: anchor },
    }),
  );
  await setPageFeatureFlag(page, "conversation-chapters", true);
  await page.goto(`/c/${slug}`);

  await expect(page.getByRole("heading", { name: "Chapter: Basil care", exact: true })).toHaveCount(
    1,
  );

  await page.getByRole("button", { name: "Conversation table of contents", exact: true }).click();
  const entry = page.getByRole("button", { name: "Chapter: Basil care", exact: true });
  await expect(entry).toBeVisible();

  // A new index replaces the outline without a reload.
  title = "Garden watering";
  await page.evaluate(
    (id) => window.dispatchEvent(new CustomEvent("shelley-chapters-updated", { detail: id })),
    conversationId,
  );
  const renamed = page.getByRole("button", { name: "Chapter: Garden watering", exact: true });
  await expect(renamed).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Chapter: Garden watering", exact: true }),
  ).toHaveCount(1);

  await renamed.click();
  await expect(page).toHaveURL(
    new RegExp(`#m-${anchor.replace(/[^a-zA-Z0-9]/g, "").slice(0, 8)}$`),
  );
  await expect(
    page.getByRole("heading", { name: "Chapter: Garden watering", exact: true }),
  ).toBeFocused();
});

test("drawer search finds a conversation by a chapter title and opens it at that chapter", async ({
  page,
  request,
}) => {
  const word = `zinnia${Date.now().toString(36)}`;
  const { slug, conversationId } = await createConversationViaAPIWithDetails(
    request,
    `echo: ${word} seedlings`,
  );
  const anchor = await firstUserMessageId(request, conversationId);
  const term = `trellis${Date.now().toString(36)}`;
  const chapter = { title: `Building the ${term}`, message_id: anchor };
  await page.route("**/api/conversations/themes", (route) =>
    route.fulfill({ json: { [conversationId]: [chapter] } }),
  );
  await page.route(`**/api/conversation/${conversationId}/themes`, (route) =>
    route.fulfill({ json: { chapters: [chapter], through_message_id: anchor } }),
  );
  await setPageFeatureFlag(page, "conversation-chapters", true);
  await page.goto("/new");

  await page.getByRole("button", { name: "Search conversations..." }).click();
  const row = page.locator(`.conversation-item[data-conversation-id="${conversationId}"]`);
  // An empty search offers the outline closed.
  const toggle = row.getByRole("button", { name: "Chapters", exact: true });
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  const outline = page.getByRole("list", { name: `Chapters in ${slug}`, exact: true });
  await expect(outline).toHaveCount(0);
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await expect(outline).toBeVisible();
  await expect(toggle).toHaveAttribute("aria-controls", (await outline.getAttribute("id"))!);

  // The chapter title alone finds the conversation, and the hit count says so.
  await page.getByTestId("conversation-query-editor").fill(term);
  await expect(row).toBeVisible();
  await expect(page.locator(".drawer-body > [role=status]")).toContainText(
    `for ${term}. 1 by chapter title.`,
  );
  const link = outline.getByRole("link", { name: chapter.title, exact: true });
  await expect(link).toBeVisible();

  await link.click();
  await expect(page).toHaveURL(new RegExp(`/c/${slug}#m-`));
  await expect(
    page.getByRole("heading", { name: `Chapter: ${chapter.title}`, exact: true }),
  ).toBeFocused();
});
