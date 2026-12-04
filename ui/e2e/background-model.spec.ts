import { expect, test } from "@playwright/test";
import { captureAnnouncements } from "./helpers";

// The background model setting in Manage Models: its empty choice names the
// model automatic picks, and a change is spoken. The test server is
// predictable-only, so the model list and the setting are stubbed.
test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

test("background model names its automatic choice and says when it changes", async ({ page }) => {
  const spoken = await captureAnnouncements(page);
  const saved: string[] = [];
  await page.route("**/api/background-model*", (route) =>
    route.fulfill({
      json: {
        model: "",
        automatic: "claude-haiku-5.5",
        automatic_display_name: "Claude Haiku 5.5",
      },
    }),
  );
  let release = () => {};
  let held = Promise.resolve();
  await page.route("**/settings", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    saved.push(route.request().postData() ?? "");
    await held;
    return route.fulfill({ json: { status: "ok" } });
  });

  await page.goto("/new");
  await page.locator(".model-picker.p-select").click();
  // Two more ready models for the setting to offer, stubbed only once the
  // composer has its catalog.
  await page.route("**/api/models", async (route) => {
    const base = (await (await route.fetch()).json()) as Record<string, unknown>[];
    await route.fulfill({
      json: [
        ...base,
        { id: "claude-haiku-5.5", display_name: "Claude Haiku 5.5", ready: true, tier: 1 },
        { id: "gpt-5.7-luna", display_name: "GPT 5.7 Luna", ready: true, tier: 1 },
      ],
    });
  });
  await page.locator(".model-picker-panel").getByRole("button", { name: "Manage models…" }).click();

  await expect(page.getByRole("heading", { name: "Background work" })).toBeVisible();
  const select = page.getByRole("combobox", { name: "Background model" });
  await expect(select.locator("option:checked")).toHaveText("Automatic (Claude Haiku 5.5)");
  await expect(select).toHaveAccessibleDescription(/goal checks/);

  // The popup keeps focus while the choice is saved, so VoiceOver stays on it.
  held = new Promise<void>((resolve) => (release = resolve));
  await select.focus();
  await select.selectOption("gpt-5.7-luna");
  await expect.poll(() => saved.length).toBe(1);
  await expect(select).toBeEnabled();
  await expect(select).toBeFocused();
  release();
  await expect.poll(spoken).toContain("Background model set to GPT 5.7 Luna.");
  await expect(select).toBeFocused();
  expect(JSON.parse(saved[0])).toEqual({ key: "background_model", value: "gpt-5.7-luna" });

  await select.selectOption("");
  await expect.poll(spoken).toContain("Background model: Automatic (Claude Haiku 5.5).");
});
