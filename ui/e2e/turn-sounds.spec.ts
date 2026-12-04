import { test, expect, type Page } from "@playwright/test";
import { createConversationViaAPIWithDetails } from "./helpers";

// Sounds for a turn's end are off until turned on; then a finished turn
// rises and a failed one falls. AudioContext is replaced by a recorder of the
// tones' frequencies.

async function recordTones(page: Page) {
  await page.addInitScript(() => {
    const tones: number[] = [];
    (window as Window & { tones?: number[] }).tones = tones;
    class FakeParam {
      value = 0;
      setValueAtTime() {}
      linearRampToValueAtTime() {}
    }
    class FakeNode {
      frequency = new FakeParam();
      gain = new FakeParam();
      type = "sine";
      connect(next: unknown) {
        return next;
      }
      start() {
        tones.push(this.frequency.value);
      }
      stop() {}
    }
    class FakeAudioContext {
      state = "running";
      currentTime = 0;
      destination = {};
      resume() {
        return Promise.resolve();
      }
      createOscillator() {
        return new FakeNode();
      }
      createGain() {
        return new FakeNode();
      }
    }
    Object.assign(window, { AudioContext: FakeAudioContext });
  });
  return () => page.evaluate(() => (window as Window & { tones?: number[] }).tones ?? []);
}

async function runPalette(page: Page, title: string) {
  await page.keyboard.press("ControlOrMeta+k");
  await page.locator(".command-palette-input").fill(title);
  await page.keyboard.press("Enter");
}

test("turn sounds are off by default, then say done and error", async ({ page, request }) => {
  const tones = await recordTones(page);
  const { slug } = await createConversationViaAPIWithDetails(request, "echo: ready");
  await page.goto(`/c/${slug}`);
  await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });

  // Off by default: the palette offers to turn them on.
  await page.keyboard.press("ControlOrMeta+k");
  await page.locator(".command-palette-input").fill("sounds");
  await expect(page.locator(".command-palette-item", { hasText: "Turn sounds on" })).toHaveCount(1);
  await page.keyboard.press("Escape");
  expect(await tones()).toEqual([]);

  await runPalette(page, "Turn sounds on");
  // Turning them on plays the done sound as a sample.
  await expect.poll(tones).toEqual([660, 880]);

  await page.getByTestId("message-input").fill("echo: loud");
  await page.getByTestId("send-button").click();
  await expect.poll(tones, { timeout: 30000 }).toEqual([660, 880, 660, 880]);

  await page.getByTestId("message-input").fill("fail the model broke");
  await page.getByTestId("send-button").click();
  await expect.poll(tones, { timeout: 30000 }).toEqual([660, 880, 660, 880, 330, 220]);
});
