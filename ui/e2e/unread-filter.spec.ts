import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import {
  captureAnnouncements,
  createConversationViaAPIWithDetails,
  fillConversationQuery,
} from "./helpers";

async function markRead(request: APIRequestContext, conversationId: string): Promise<void> {
  const snapshot = await request.get("/api/conversations/snapshot");
  expect(snapshot.ok()).toBeTruthy();
  const { conversations } = await snapshot.json();
  const conversation = conversations.find(
    (c: { conversation_id: string }) => c.conversation_id === conversationId,
  );
  expect(conversation).toBeTruthy();
  const response = await request.post(`/api/conversation/${conversationId}/read`, {
    data: { read_at: conversation.last_attention_at },
  });
  expect(response.ok()).toBeTruthy();
}

// Unread lives in the Activity popover; it toggles the is:unread search term.
async function toggleUnread(page: Page) {
  const trigger = page.getByTestId("activity-filter");
  await trigger.click();
  const toggle = page.getByTestId("unread-toggle");
  await expect(toggle).toBeFocused();
  await toggle.click();
  await page.keyboard.press("Escape");
  await expect(trigger).toBeFocused();
}

test("unread filter toggles from Activity, combines with text and tags, and updates on read", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const spoken = await captureAnnouncements(page);
  await page.goto("/new");
  await expect(page.getByTestId("message-input")).toBeVisible();
  const unread = await createConversationViaAPIWithDetails(request, "echo: unread filter needle");
  const read = await createConversationViaAPIWithDetails(request, "echo: unread filter needle");
  await markRead(request, read.conversationId);
  const tag = `unread-${unread.conversationId}`;
  for (const id of [unread.conversationId, read.conversationId]) {
    expect(
      (await request.post(`/api/conversation/${id}/tags`, { data: { tags: [tag] } })).ok(),
    ).toBeTruthy();
  }
  await page.reload();
  const unreadRow = page.locator(
    `.conversation-item[data-conversation-id="${unread.conversationId}"]`,
  );
  const readRow = page.locator(`.conversation-item[data-conversation-id="${read.conversationId}"]`);
  await expect(unreadRow).toHaveClass(/conversation-item-unread/);
  await expect(readRow).toBeVisible();
  await page.getByRole("button", { name: "Search conversations...", exact: true }).click();
  const query = page.locator(".drawer-search-input");
  const trigger = page.getByTestId("activity-filter");
  await expect(trigger).toHaveAttribute("aria-haspopup", "dialog");
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  await expect(trigger).toHaveAccessibleName("Activity filters");

  await toggleUnread(page);
  await expect(query).toHaveAttribute("data-query-value", "is:unread ");
  await expect(trigger).toHaveAccessibleName("Activity filters: unread or working");
  await expect.poll(spoken).toContain("Showing unread or working conversations.");
  await expect(unreadRow).toBeVisible();
  await expect(readRow).toBeHidden();
  await trigger.click();
  await expect(page.getByTestId("unread-toggle")).toBeChecked();
  await page.keyboard.press("Escape");

  await fillConversationQuery(query, `is:unread tag:${tag} needle`);
  await expect(unreadRow).toBeVisible();
  await expect(readRow).toBeHidden();
  await toggleUnread(page);
  await expect(query).toHaveAttribute("data-query-value", `tag:${tag} needle `);
  await expect.poll(spoken).toContain("Unread filter off.");
  await expect(readRow).toBeVisible();
  await toggleUnread(page);
  await expect(readRow).toBeHidden();
  await markRead(request, unread.conversationId);
  await expect(unreadRow).toBeHidden();
  await query
    .locator('[data-conversation-query-token="unread"] .conversation-query-token-delete')
    .click();
  await expect(query).toHaveAttribute("data-query-value", `tag:${tag} needle `);
  await expect(unreadRow).toBeVisible();
  await expect(readRow).toBeVisible();
});

test("the unread filter also keeps read chats with foreground, background, or delegated work", async ({
  page,
  request,
}) => {
  const { conversationId } = await createConversationViaAPIWithDetails(
    request,
    "echo: working filter",
  );
  let activity = "foreground";
  await page.route("**/api/stream2*", (route) => route.abort());
  await page.route("**/api/conversations/snapshot", async (route) => {
    const response = await route.fetch();
    const snapshot = await response.json();
    const parent = snapshot.conversations.find(
      (c: { conversation_id: string }) => c.conversation_id === conversationId,
    );
    expect(parent).toBeTruthy();
    // Other specs' chats share this server; keep only ours so idle means empty.
    snapshot.conversations = [parent];
    Object.assign(parent, {
      unread: false,
      working: activity === "foreground",
      running_background_jobs: activity === "background" ? 1 : 0,
    });
    if (activity === "delegated") {
      snapshot.conversations.push({
        ...parent,
        conversation_id: "working-filter-child",
        parent_conversation_id: conversationId,
        user_initiated: false,
        working: true,
      });
    }
    await route.fulfill({ response, json: snapshot });
  });
  await page.setViewportSize({ width: 1280, height: 900 });
  for (activity of ["foreground", "background", "delegated", "idle"]) {
    await page.goto("/new");
    await page.getByRole("button", { name: "Search conversations...", exact: true }).click();
    await toggleUnread(page);
    const row = page.locator(`.conversation-item[data-conversation-id="${conversationId}"]`);
    if (activity === "idle") {
      await expect(row).toBeHidden();
      await expect(page.getByTestId("unread-filter-empty")).toBeVisible();
      // The pressed button goes with the empty state; focus lands on the list it
      // brings back, whose first row is the new conversation's draft row.
      await page.getByRole("button", { name: "Clear unread filter", exact: true }).focus();
      await page.keyboard.press("Enter");
      await expect(page.locator(".drawer .conversation-item").first()).toBeFocused();
      await expect(row).toBeVisible();
    } else {
      await expect(row).toBeVisible();
      await expect(row).not.toHaveClass(/conversation-item-unread/);
    }
  }
});
