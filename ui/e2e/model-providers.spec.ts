import { expect, test, type Page } from "@playwright/test";
import { captureAnnouncements } from "./helpers";

// What VoiceOver hears around saved provider accounts: the Connect form, its
// endpoint presets, the provider groups in Manage Models, and picker options
// that two accounts (or a custom model) would otherwise read the same. The
// test server is predictable-only, so the provider API is stubbed here.
test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

const account = {
  provider_id: "acct-work",
  provider_type: "openai",
  endpoint: "https://openrouter.ai/api/v1",
  display_name: "Work",
  has_api_key: true,
  model_count: 2,
};

async function stubProviders(page: Page, options: { holdCreate?: Promise<void> } = {}) {
  const providers: (typeof account)[] = [];
  await page.route("**/api/model-providers", async (route) => {
    if (route.request().method() === "POST") {
      await options.holdCreate;
      providers.push(account);
      return route.fulfill({ json: account });
    }
    return route.fulfill({ json: providers });
  });
  await page.route("**/api/model-providers/*/refresh", (route) => route.fulfill({ json: account }));
  return providers;
}

async function openAddModels(page: Page) {
  await page.goto("/new");
  await page.locator(".model-picker.p-select").click();
  await page.locator(".model-picker-panel").getByRole("button", { name: "Manage models…" }).click();
  await page.getByRole("button", { name: "+ Add Models" }).click();
  await expect(page.getByTestId("model-provider-form")).toBeVisible();
}

test("connecting a provider says what it is doing and names the account", async ({ page }) => {
  const spoken = await captureAnnouncements(page);
  await stubProviders(page);
  await openAddModels(page);

  await expect(page.getByTestId("model-mode-provider")).toHaveAttribute("aria-pressed", "true");
  const types = page.getByRole("group", { name: "Provider / API Format" }).first();
  await types.getByRole("button", { name: "OpenAI (Chat API)" }).click();

  // Down arrow in the endpoint opens the presets with focus inside; Escape
  // puts focus back in the endpoint field.
  const endpoint = page.locator("#provider-endpoint");
  await endpoint.focus();
  await page.keyboard.press("ArrowDown");
  const presets = page.getByRole("menu", { name: "Endpoint presets" });
  await expect(presets).toBeVisible();
  await expect
    .poll(() => presets.evaluate((menu) => menu.contains(document.activeElement)))
    .toBe(true);
  await page.keyboard.press("Escape");
  await expect(endpoint).toBeFocused();

  await page.getByRole("button", { name: "Endpoint presets" }).click();
  await presets.getByRole("menuitem", { name: /OpenRouter/ }).click();
  await expect(endpoint).toHaveValue("https://openrouter.ai/api/v1");
  await page.getByTestId("provider-api-key").fill("sk-test");
  await page.getByTestId("provider-display-name").fill("Work");
  await page.getByRole("button", { name: "Connect", exact: true }).click();

  await expect.poll(spoken).toContain("Connecting to openrouter.ai");
  await expect.poll(spoken).toContain("Connected Work: 2 models");
  await expect(page.getByTestId("model-provider-form")).toBeHidden();

  // The account is a heading, and its actions say which account they act on.
  await expect(page.getByRole("heading", { name: "Work", level: 3, exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Edit provider, Work" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Remove, Work" })).toBeVisible();
  await page.getByRole("button", { name: "Refresh models, Work" }).click();
  await expect.poll(spoken).toContain("Refreshing models for Work");
  await expect.poll(spoken).toContain("Work: 2 models");
});

test("Escape while connecting says why the dialog stays open", async ({ page }) => {
  const spoken = await captureAnnouncements(page);
  let release!: () => void;
  await stubProviders(page, { holdCreate: new Promise<void>((done) => (release = done)) });
  await openAddModels(page);

  await page.getByTestId("provider-api-key").fill("sk-test");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(page.getByRole("button", { name: "Saving…" })).toBeVisible();
  // The button keeps focus while it is busy, so VoiceOver stays on it.
  await expect(page.getByRole("button", { name: "Saving…" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect
    .poll(spoken)
    .toContain("Still connecting. The dialog can close when it finishes.");
  await expect(page.getByTestId("model-provider-form")).toBeVisible();
  release();
  await expect(page.getByTestId("model-provider-form")).toBeHidden();
});

test("picker options name their account and a custom model's host", async ({ page }) => {
  await page.route("**/api/models", async (route) => {
    const base = (await (await route.fetch()).json()) as Record<string, unknown>[];
    const routeModel = (source_id: string, source: string, wire: string) => ({
      id: `provider:${btoa(source_id)}:${btoa(wire)}`,
      display_name: "Haiku",
      api_model_name: wire,
      source_id,
      source,
      ready: true,
      tier: 1,
    });
    await route.fulfill({
      json: [
        ...base,
        routeModel("acct-work", "Work", "anthropic/claude-haiku-5"),
        routeModel("acct-home", "Home", "anthropic/claude-haiku-5"),
        {
          id: "my-custom",
          display_name: "Mine",
          source: "custom",
          base_url: "https://api.example.com/v1",
          ready: true,
          tier: 1,
        },
      ],
    });
  });
  await page.goto("/new");
  await page.locator(".model-picker.p-select").click();
  const panel = page.locator(".model-picker-panel");
  await expect(panel.getByRole("option", { name: /, Work$/ })).toHaveCount(1);
  await expect(panel.getByRole("option", { name: /, Home$/ })).toHaveCount(1);
  await expect(
    panel.getByRole("option", { name: /, custom model at api\.example\.com$/ }),
  ).toHaveCount(1);
});
