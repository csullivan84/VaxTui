import { test, expect, type Page } from "@playwright/test";
import { createConversationViaAPIWithDetails } from "./helpers";

// Spoken progress for long turns is off until chosen; once chosen it speaks
// after that many minutes without other speech, saying what runs.

async function captureSpeech(page: Page) {
  await page.addInitScript(() => {
    const spoken: string[] = [];
    (window as Window & { spoken?: string[] }).spoken = spoken;
    window.addEventListener("shelley:a11y-announce", (event) => {
      spoken.push((event as CustomEvent<{ text: string }>).detail.text);
    });
  });
  return () => page.evaluate(() => (window as Window & { spoken?: string[] }).spoken ?? []);
}

test("spoken progress is chosen in preferences and the palette, then speaks", async ({
  page,
  request,
}) => {
  const spoken = await captureSpeech(page);
  await page.clock.install();
  const { conversationId, slug } = await createConversationViaAPIWithDetails(
    request,
    "echo: ready",
  );
  await page.goto(`/c/${slug}`);
  await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });

  // The palette cycles off, 2, 5, 10 minutes.
  await page.keyboard.press("ControlOrMeta+k");
  await page.locator(".command-palette-input").fill("Speak progress after 2 minutes");
  await page.keyboard.press("Enter");
  await expect.poll(spoken).toContain("Spoken progress after 2 minutes without speech.");

  // The screen reader preferences show the same choice and can change it.
  await page.locator("[data-a11y-transcript]").focus();
  await page.keyboard.press("?");
  const select = page.getByRole("combobox", { name: "Spoken progress during long turns" });
  await expect(select).toHaveValue("2");
  await select.selectOption("5");
  await expect.poll(spoken).toContain("Spoken progress after 5 minutes without speech.");
  await select.selectOption("2");
  await page.keyboard.press("Escape");

  await page.getByTestId("message-input").fill("bash: sleep 600");
  await page.getByTestId("send-button").click();
  try {
    await expect(page.getByTestId("agent-thinking")).toBeVisible({ timeout: 30000 });
    const before = (await spoken()).length;
    await page.clock.runFor(60_000);
    expect((await spoken()).slice(before).filter((t) => t.startsWith("Still working"))).toEqual([]);
    await page.clock.runFor(75_000);
    await expect
      .poll(async () => (await spoken()).find((t) => t.startsWith("Still working")))
      .toMatch(
        /^Still working, 2 minutes\. Running command sleep 600, (\d+ minutes?|under a minute)\.$/,
      );
  } finally {
    await request.post(`/api/conversation/${conversationId}/cancel`);
  }
});
