import { expect, test } from "@playwright/test";
import {
  createConversationViaAPIWithDetails,
  selectWorkspace,
  testWorkingDirectory,
} from "./helpers";

test.use({ viewport: { width: 1280, height: 720 }, isMobile: false, hasTouch: false });

// The Workbench terminal's pin saves on the server and the tab shows the new
// scope: unpinned it shows in every conversation, pinned only in its own.
test("unpinning a Workbench terminal shows it unpinned", async ({ page, request }) => {
  await selectWorkspace(page, request, testWorkingDirectory());
  const { conversationId } = await createConversationViaAPIWithDetails(request, "terminal pin");
  await page.goto(`/c/${conversationId}`);
  const command = `sleep 60 # ${conversationId}`;
  await page.getByTestId("message-input").fill(`!${command}`);
  await page.getByTestId("send-button").click();
  await expect(page.locator(".terminal-panel-tab-running")).toHaveCount(1);

  const pin = page.locator(".terminal-panel-tab-pin");
  await expect(pin).toHaveAccessibleName("Unpin to show in all conversations");
  await expect(pin).toBeEnabled();
  await pin.click();

  await expect(pin).toHaveAccessibleName("Pin to this conversation");
  await expect(pin).not.toHaveClass(/terminal-panel-tab-pin-pinned/);
  const terminals: Array<{ id: string; conversation_id: string | null; command: string }> = await (
    await request.get("/api/terminals")
  ).json();
  const terminal = terminals.find((t) => t.command === command);
  expect(terminal).toBeDefined();
  expect(terminal!.conversation_id).toBeNull();
  await request.delete(`/api/terminals/${terminal!.id}`);
});

// A failed pin change is spoken once and stays on screen until the next press.
test("a failed pin change stays on screen", async ({ page, request }) => {
  await page.addInitScript(() => {
    (window as unknown as { spoken: string[] }).spoken = [];
    window.addEventListener("shelley:a11y-announce", (event) => {
      const { text, politeness } = (event as CustomEvent<{ text: string; politeness: string }>).detail;
      (window as unknown as { spoken: string[] }).spoken.push(`${politeness}: ${text}`);
    });
  });
  await selectWorkspace(page, request, testWorkingDirectory());
  const { conversationId } = await createConversationViaAPIWithDetails(request, "terminal pin fail");
  await page.goto(`/c/${conversationId}`);
  const command = `sleep 60 # ${conversationId}`;
  await page.getByTestId("message-input").fill(`!${command}`);
  await page.getByTestId("send-button").click();
  await expect(page.locator(".terminal-panel-tab-running")).toHaveCount(1);

  let fail = true;
  await page.route("**/api/terminals/*/scope", async (route) => {
    if (fail) await route.fulfill({ status: 500, body: "scope store unavailable" });
    else await route.continue();
  });
  const pin = page.locator(".terminal-panel-tab-pin");
  await expect(pin).toBeEnabled();
  await pin.click();

  const error = page.locator(".terminal-panel-scope-error");
  await expect(error).toContainText("scope store unavailable");
  await expect
    .poll(() => page.evaluate(() => (window as unknown as { spoken: string[] }).spoken))
    .toContain("assertive: scope store unavailable");
  await expect(pin).toHaveAccessibleName("Unpin to show in all conversations");

  fail = false;
  await pin.click();
  await expect(pin).toHaveAccessibleName("Pin to this conversation");
  await expect(error).toHaveCount(0);

  const terminals: Array<{ id: string; command: string }> = await (
    await request.get("/api/terminals")
  ).json();
  const terminal = terminals.find((t) => t.command === command);
  if (terminal) await request.delete(`/api/terminals/${terminal.id}`);
});
