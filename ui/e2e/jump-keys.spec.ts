import { expect, test, type Page } from "@playwright/test";
import { captureAnnouncements, createConversationViaAPIWithDetails } from "./helpers";

// Ctrl+M then R, E or T moves focus to the last reply, error or tool result
// and says what it reached; N and P do the same for your own messages.
test.use({ viewport: { width: 1280, height: 900 }, isMobile: false, hasTouch: false });

async function chord(page: Page, key: string) {
  await page.keyboard.press("Control+m");
  await page.keyboard.press(key);
}

test("Ctrl+M jumps to the last reply, error and tool result", async ({ page, request }) => {
  const spoken = await captureAnnouncements(page);
  const { conversationId } = await createConversationViaAPIWithDetails(request, "bash: exit 3");
  await page.goto(`/c/${conversationId}`);
  const input = page.getByTestId("message-input");
  await input.fill("markdown: All good here.");
  await page.getByTestId("send-button").click();
  await expect(page.locator(".message-agent").last()).toContainText("All good here.");
  await expect(page.getByTestId("agent-thinking")).toBeHidden();
  const said = async () => (await spoken()).at(-1);
  await expect(page.locator(".bash-tool-header")).toHaveAttribute("aria-label", /exit code 3/);

  await input.focus();
  await chord(page, "e");
  await expect(page.locator(".bash-tool-header")).toBeFocused();
  await expect.poll(said).toBe("Last error: bash exit 3, failed.");
  await expect(input).toHaveValue("");

  await chord(page, "t");
  await expect(page.locator(".bash-tool-header")).toBeFocused();
  await expect.poll(said).toBe("Last tool result: bash exit 3, failed.");
  // The card was already in view: nothing scrolled, so follow mode stays on.
  await expect(page.locator(".scroll-to-bottom-button")).toBeHidden();

  await chord(page, "r");
  const reply = page.locator(".message-agent", { hasText: "All good here." }).last();
  await expect(reply).toBeFocused();
  await expect.poll(said).toBe("Last reply: All good here.");

  await chord(page, "p");
  await expect(page.locator(".message-user:focus")).toHaveCount(1);
  await expect.poll(said).toMatch(/^Your message \d+ of \d+ shown\.$/);

  // The newest error is now an error row, not the failed command.
  await input.fill("error: provider fell over");
  await page.getByTestId("send-button").click();
  const errorRow = page.locator(".message-error").last();
  await expect(errorRow).toBeVisible();
  await expect(page.getByTestId("agent-thinking")).toBeHidden();
  await chord(page, "e");
  await expect(errorRow).toBeFocused();
  await expect.poll(said).toMatch(/^Last error: .*provider fell over/);

  // Brevity hides tool rows: a tool jump says so, names the toggle, and
  // leaves focus where it was.
  await input.focus();
  await page.keyboard.press("ControlOrMeta+Shift+Y");
  await chord(page, "t");
  await expect
    .poll(said)
    .toMatch(
      /^Tool results are hidden in this view\. Brevity, (Command|Control)\+Shift\+Y, shows them\.$/,
    );
  await expect(input).toBeFocused();
});

test("a conversation without errors says so", async ({ page, request }) => {
  const spoken = await captureAnnouncements(page);
  const { conversationId } = await createConversationViaAPIWithDetails(request, "Hello");
  await page.goto(`/c/${conversationId}`);
  const input = page.getByTestId("message-input");
  await input.focus();
  await chord(page, "e");
  await expect.poll(async () => (await spoken()).at(-1)).toBe("No errors in this conversation.");
  await expect(input).toBeFocused();
});

test("Ctrl+M then P and N walk one message at a time", async ({ page, request }) => {
  await page.setViewportSize({ width: 1280, height: 420 });
  const spoken = await captureAnnouncements(page);
  const { conversationId } = await createConversationViaAPIWithDetails(request, "echo message 1");
  await page.goto(`/c/${conversationId}`);
  const input = page.getByTestId("message-input");
  await expect(input).toBeVisible({ timeout: 30000 });
  for (let i = 2; i <= 6; i++) {
    await input.fill(`echo message ${i}`);
    await page.getByTestId("send-button").click();
    await expect(page.locator(".message-user", { hasText: `echo message ${i}` })).toBeVisible();
    await expect(page.getByTestId("agent-thinking")).toBeHidden();
  }
  const said = async () => (await spoken()).at(-1);
  await input.focus();
  await chord(page, "p");
  await expect.poll(said).toMatch(/^Your message \d of 6 shown\.$/);
  const first = Number((await said())!.match(/\d/)![0]);
  expect(first).toBeGreaterThan(1);
  // Each press moves on from the message the last one reached.
  for (let n = first - 1; n >= 1; n--) {
    await chord(page, "p");
    await expect.poll(said).toBe(`Your message ${n} of 6 shown.`);
    await expect(page.locator(".message-user:focus")).toContainText(`echo message ${n}`);
  }
  // And forward again from the first, which sits below the top of the list.
  for (let n = 2; n <= 6; n++) {
    await chord(page, "n");
    await expect.poll(said).toBe(`Your message ${n} of 6 shown.`);
    await expect(page.locator(".message-user:focus")).toContainText(`echo message ${n}`);
  }
});
