import { expect, test, type Locator, type Page, type Route } from "@playwright/test";
import {
  captureAnnouncements,
  createConversationViaAPIWithDetails,
  setPageFeatureFlag,
} from "./helpers";

// /rename and /tag open editors. Suggestions cost a model call, so these
// specs serve the suggestion routes themselves and count every request.

test.use({
  viewport: { width: 1280, height: 720 },
  isMobile: false,
  hasTouch: false,
});

function countSuggestionRequests(page: Page) {
  let count = 0;
  page.on("request", (request) => {
    if (/\/(rename-suggestion|tag-suggestions)$/.test(request.url())) count++;
  });
  return () => count;
}

// Answers the next request to url only once release() is called, so a test
// can look at a button while its request is in flight.
async function holdNextRequest(
  page: Page,
  url: string,
  answer: Parameters<Route["fulfill"]>[0],
) {
  let release!: () => void;
  const held = new Promise<void>((done) => (release = done));
  await page.route(
    url,
    async (route) => {
      await held;
      await route.fulfill(answer);
    },
    { times: 1 },
  );
  return release;
}

// A busy button stays enabled, marked aria-disabled, so it keeps focus.
async function expectBusyButKeepsFocus(button: Locator) {
  await expect(button).toHaveAttribute("aria-disabled", "true");
  await expect(button).not.toHaveAttribute("disabled");
  await expect(button).toBeFocused();
}

// Runs a command that opens an editor, and checks focus stays in the editor
// once the composer has had a frame to take it back after the send.
async function openEditor(page: Page, command: string, title: string) {
  await page.getByTestId("message-input").fill(command);
  await page.getByTestId("send-button").click();
  const dialog = page.getByRole("dialog", { name: title });
  await expect(dialog).toBeVisible();
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await expect(page.getByTestId("message-input")).not.toBeFocused();
  expect(await dialog.evaluate((element) => element.contains(document.activeElement))).toBe(true);
  return dialog;
}

test("with suggestions off, the editors offer none and Save persists", async ({
  page,
  request,
}) => {
  const { slug, conversationId } = await createConversationViaAPIWithDetails(
    request,
    "echo: editors without suggestions",
  );
  await setPageFeatureFlag(page, "name-and-tag-suggestions", false);
  const suggestionRequests = countSuggestionRequests(page);
  const spoken = await captureAnnouncements(page);
  await page.goto(`/c/${slug}`);
  await expect(page.getByTestId("message").first()).toBeVisible();

  const dialog = await openEditor(page, "/rename", "Rename chat");
  const name = dialog.getByRole("textbox", { name: "Chat name" });
  await expect(name).toBeFocused();
  await expect(name).toHaveValue(slug);
  await expect(dialog.getByRole("button", { name: "Suggest a new name" })).toHaveCount(0);
  const renamed = `renamed-${Date.now().toString(36)}`;
  await name.fill(renamed);
  // A save the server refuses keeps focus on Save and says why.
  const refuse = await holdNextRequest(page, `**/api/conversation/${conversationId}/rename`, {
    status: 500,
    body: "rename refused",
  });
  const saveName = dialog.getByRole("button", { name: "Save", exact: true });
  await saveName.click();
  await expectBusyButKeepsFocus(saveName);
  refuse();
  await expect(dialog.getByRole("alert")).toContainText("rename refused");
  await expect(saveName).toBeFocused();
  await saveName.click();
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId("message-input")).toBeFocused();
  await expect
    .poll(
      async () =>
        (await (await request.get(`/api/conversation/${conversationId}`)).json()).conversation.slug,
    )
    .toBe(renamed);
  expect(await spoken()).toContain(`Renamed to ${renamed}.`);

  const tags = await openEditor(page, "/tag", "Edit tags");
  await expect(tags.getByRole("button", { name: "Suggest tags" })).toHaveCount(0);
  const input = tags.getByRole("textbox", { name: "New tag" });
  await expect(input).toBeFocused();
  await input.fill("#garden");
  await input.press("Enter");
  // Add by button returns focus to the field for the next tag.
  await input.fill("herbs");
  await tags.getByRole("button", { name: "Add", exact: true }).click();
  await expect(input).toBeFocused();
  await expect(tags.getByRole("list", { name: "Tags" }).getByRole("listitem")).toHaveCount(2);

  // Removing the first tag moves focus to the next remove button.
  await tags.getByRole("button", { name: "Remove tag: garden" }).click();
  await expect(tags.getByRole("button", { name: "Remove tag: herbs" })).toBeFocused();
  await tags.getByRole("button", { name: "Save", exact: true }).click();
  await expect(tags).toBeHidden();
  await expect(page.getByTestId("message-input")).toBeFocused();
  await expect
    .poll(
      async () =>
        (await (await request.get(`/api/conversation/${conversationId}`)).json()).conversation.tags,
    )
    .toBe(`["herbs"]`);

  // /tag +x -y says what changed, not what was asked for.
  await page.getByTestId("message-input").fill("/tag +Herbs -nope");
  await page.getByTestId("send-button").click();
  await expect.poll(spoken).toContain("No tags changed.");
  await page.getByTestId("message-input").fill("/tag +basil -herbs");
  await page.getByTestId("send-button").click();
  await expect.poll(spoken).toContain("Added basil. Removed herbs.");

  expect(suggestionRequests()).toBe(0);
});

test("with suggestions on, opening asks nothing and a suggestion only changes the draft", async ({
  page,
  request,
}) => {
  const { slug, conversationId } = await createConversationViaAPIWithDetails(
    request,
    "echo: editors with suggestions",
  );
  const suggested = `suggested-${Date.now().toString(36)}`;
  await page.route(`**/api/conversation/${conversationId}/rename-suggestion`, (route) =>
    route.fulfill({ json: { slug: suggested } }),
  );
  await page.route(`**/api/conversation/${conversationId}/tag-suggestions`, (route) =>
    route.fulfill({ json: { tags: ["basil"] } }),
  );
  await setPageFeatureFlag(page, "name-and-tag-suggestions", true);
  const suggestionRequests = countSuggestionRequests(page);
  const spoken = await captureAnnouncements(page);
  await page.goto(`/c/${slug}`);
  await expect(page.getByTestId("message").first()).toBeVisible();

  const dialog = await openEditor(page, "/rename", "Rename chat");
  const suggest = dialog.getByRole("button", { name: "Suggest a new name" });
  await expect(suggest).toBeVisible();
  expect(suggestionRequests()).toBe(0);
  // A failed suggestion keeps focus on the button and says why.
  await page.route(
    `**/api/conversation/${conversationId}/rename-suggestion`,
    (route) => route.fulfill({ status: 503, body: "no cheap model" }),
    { times: 1 },
  );
  await suggest.click();
  await expect(dialog.getByRole("alert")).toContainText("no cheap model");
  await expect(suggest).toBeFocused();
  await suggest.click();
  const name = dialog.getByRole("textbox", { name: "Chat name" });
  await expect(name).toHaveValue(suggested);
  await expect(name).toBeFocused();
  expect(await spoken()).toContain(`Suggested ${suggested}. Save to keep it.`);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId("message-input")).toBeFocused();
  const stored = await (await request.get(`/api/conversation/${conversationId}`)).json();
  expect(stored.conversation.slug).toBe(slug);

  const tags = await openEditor(page, "/tag", "Edit tags");
  await expect(tags.getByRole("button", { name: "Suggest tags" })).toBeVisible();
  expect(suggestionRequests()).toBe(2);
  // The button reads "Suggesting…" while it works.
  const suggestTags = tags.getByRole("button", { name: /^Suggest(ing…| tags)$/ });
  const answer = await holdNextRequest(page, `**/api/conversation/${conversationId}/tag-suggestions`, {
    json: { tags: ["basil"] },
  });
  await suggestTags.click();
  await expectBusyButKeepsFocus(suggestTags);
  answer();
  await expect(tags.getByRole("listitem")).toHaveText(/basil\s*suggested/);
  await expect.poll(spoken).toContain("Suggested basil. Save to keep.");
  await expect(suggestTags).toBeFocused();
  await page.route(
    `**/api/conversation/${conversationId}/tags`,
    (route) => route.fulfill({ status: 500, body: "tags refused" }),
    { times: 1 },
  );
  const saveTags = tags.getByRole("button", { name: "Save", exact: true });
  await saveTags.click();
  await expect(tags.getByRole("alert")).toContainText("tags refused");
  await expect(saveTags).toBeFocused();
  await saveTags.click();
  await expect(tags).toBeHidden();
  await expect(page.getByTestId("message-input")).toBeFocused();
  await expect
    .poll(
      async () =>
        (await (await request.get(`/api/conversation/${conversationId}`)).json()).conversation.tags,
    )
    .toBe(`["basil"]`);
});
