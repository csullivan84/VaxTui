import { test, expect, type Page } from "@playwright/test";
import { createConversationViaAPIWithDetails } from "./helpers";

// What VoiceOver hears from the running work strip: one landmark with a
// heading, a toggle named by its counts, the palette route to it, the turn's
// end saying what still runs, and a stopped command spoken at once although
// the strip sits inside the transcript.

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

// Every text the status announcer shows. It holds one message at a time, and
// the predictable model's instant replies replace it faster than a poll.
async function captureAnnouncer(page: Page) {
  await page.addInitScript(() => {
    const heard: string[] = [];
    (window as Window & { heard?: string[] }).heard = heard;
    new MutationObserver(() => {
      const text = document.querySelector('[data-testid="status-announcer"]')?.textContent?.trim();
      if (text && text !== heard[heard.length - 1]) heard.push(text);
    }).observe(document, { subtree: true, childList: true, characterData: true });
  });
  return () => page.evaluate(() => (window as Window & { heard?: string[] }).heard ?? []);
}

async function runPalette(page: Page, title: string) {
  await page.keyboard.press("ControlOrMeta+k");
  await page.locator(".command-palette-input").fill(title);
  await page.keyboard.press("Enter");
}

test("running work is one named landmark that the palette focuses", async ({ page, request }) => {
  const spoken = await captureSpeech(page);
  const heard = await captureAnnouncer(page);
  const { conversationId, slug } = await createConversationViaAPIWithDetails(
    request,
    "echo: ready",
  );
  await page.goto(`/c/${slug}`);
  await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });

  // No running work yet: the palette says so instead of doing nothing.
  await runPalette(page, "Go to running work");
  await expect.poll(spoken).toContain("No running work.");

  await page.getByTestId("message-input").fill("bash-bg: echo ready; sleep 600");
  await page.getByTestId("send-button").click();
  try {
    const announcer = page.getByTestId("status-announcer");
    await expect(announcer).toContainText("1 task still running.", { timeout: 30000 });

    // Idle with a task running: the status bar says so in words.
    await expect(page.getByTestId("background-work-running")).toHaveText("Background work running");
    await expect(page.getByTestId("agent-thinking")).toHaveAttribute("aria-hidden", "true");

    const strip = page.getByRole("region", { name: "Running work", exact: true });
    await expect(strip.getByRole("heading", { name: "Running work" })).toHaveCount(1);
    const toggle = strip.getByRole("button", { name: "Running work: 1 task", exact: true });
    await expect(toggle).toBeVisible();

    await runPalette(page, "Go to running work");
    await expect(toggle).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    // Flattened: no second region inside the strip.
    await expect(strip.getByRole("region")).toHaveCount(0);

    // Stop from the keyboard, focus inside the transcript: still heard at once.
    const stop = strip.getByRole("button", { name: "Stop command: echo ready; sleep 600" });
    await stop.focus();
    await page.keyboard.press("Enter");
    await expect
      .poll(
        async () =>
          (await heard()).some((t) => t.includes("Command stopped: echo ready; sleep 600.")),
        {
          timeout: 15000,
        },
      )
      .toBe(true);
  } finally {
    const jobs = await (
      await request.get(`/api/conversation/${conversationId}/background-jobs`)
    ).json();
    for (const { job_id } of jobs ?? []) {
      await request.post(`/api/conversation/${conversationId}/background-jobs/${job_id}/kill`);
    }
  }
});

test("a background job's end is spoken with its exit status", async ({ page, request }) => {
  const spoken = await captureSpeech(page);
  const { slug } = await createConversationViaAPIWithDetails(request, "echo: ready");
  await page.goto(`/c/${slug}`);
  await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });
  await page.getByTestId("message-input").fill("bash-bg: echo failing; exit 3");
  await page.getByTestId("send-button").click();
  await expect
    .poll(spoken, { timeout: 30000 })
    .toContain("Background job failed, exit 3: `echo failing; exit 3`");
  // Once, though the notice is queued, recorded and its card remounted.
  await page.reload();
  await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });
  await expect(page.getByTestId("bash-tool-finished-job")).toBeVisible({ timeout: 30000 });
  expect((await spoken()).filter((t) => t.startsWith("Background job"))).toEqual([]);
});
