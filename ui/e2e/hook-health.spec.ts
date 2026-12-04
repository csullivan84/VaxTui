import { test, expect, type Page } from "@playwright/test";
import { createConversationViaAPIWithDetails } from "./helpers";

type HookHealth = {
  episode_id: number;
  revision: number;
  active: boolean;
  dismissed: boolean;
  failures: number;
  last_failure_at: string;
  conversation_id: string;
};

const failed = (overrides: Partial<HookHealth> = {}): HookHealth => ({
  episode_id: 1,
  revision: 1,
  active: true,
  dismissed: false,
  failures: 1,
  last_failure_at: "2026-11-14T23:00:00Z",
  conversation_id: "hook-chat",
  ...overrides,
});

const healthy = (revision = 0): HookHealth =>
  failed({
    episode_id: 0,
    revision,
    active: false,
    dismissed: false,
    failures: 0,
    last_failure_at: "",
    conversation_id: "",
  });

async function mockHookStream(page: Page, current: () => HookHealth) {
  const connections = { count: 0 };
  await page.route(
    (url) => url.pathname === "/api/stream2",
    async (route) => {
      connections.count++;
      await route.fulfill({
        status: 200,
        contentType: "text/event-stream",
        body: [{ hook_health: current() }, { heartbeat: true }]
          .map((frame) => `data: ${JSON.stringify(frame)}\n\n`)
          .join(""),
      });
    },
  );
  return connections;
}

// Records what the app hands its screen reader announcer, from page load on.
async function captureSpeech(page: Page) {
  await page.addInitScript(() => {
    const spoken: { text: string; politeness: string }[] = [];
    (window as Window & { spoken?: typeof spoken }).spoken = spoken;
    window.addEventListener("shelley:a11y-announce", (event) => {
      const { text, politeness } = (event as CustomEvent<{ text: string; politeness: string }>)
        .detail;
      spoken.push({ text, politeness });
    });
  });
  return async () =>
    (
      await page.evaluate(
        () => (window as Window & { spoken?: { text: string; politeness: string }[] }).spoken ?? [],
      )
    ).filter((a) => a.text.startsWith("Hook end-of-turn"));
}

// Opens the notice's Details and checks the failure count there.
async function expectFailures(page: Page, failures: number) {
  await page.getByRole("button", { name: "Hook failure details" }).click();
  const panel = page.getByRole("dialog", { name: "Hook failure details" });
  await expect(
    panel
      .locator("dt", { hasText: "Consecutive failures" })
      .locator("xpath=following-sibling::dd[1]"),
  ).toHaveText(String(failures));
  await page.keyboard.press("Escape");
  await expect(panel).toBeHidden();
}

async function troubleshoot(page: Page) {
  const panel = page.getByRole("dialog", { name: "Hook failure details" });
  if (!(await panel.isVisible())) {
    await page.getByRole("button", { name: "Hook failure details" }).click();
  }
  await panel.getByRole("button", { name: "Troubleshoot this hook in a new chat" }).click();
}

test.describe("End-of-turn hook health", () => {
  test("fits narrow screens and keeps the count and next step in Details", async ({ page }) => {
    let current = failed();
    await mockHookStream(page, () => current);

    for (const width of [320, 390]) {
      await page.setViewportSize({ width, height: 844 });
      for (const failures of [1, 111]) {
        current = failed({ failures });
        await page.goto("/new");
        const notice = page.getByTestId("hook-health-notice");
        await expect(notice).toBeVisible();
        await page.evaluate(() => document.fonts.ready);
        const layout = await notice.evaluate((element) => {
          const title = element.querySelector<HTMLElement>("[data-testid=hook-health-title]")!;
          const range = document.createRange();
          range.selectNodeContents(title);
          return {
            titleLines: range.getClientRects().length,
            width: element.clientWidth,
            scrollWidth: element.scrollWidth,
          };
        });
        expect(layout.titleLines).toBe(1);
        expect(layout.scrollWidth).toBeLessThanOrEqual(layout.width);
        // The count and the next step are behind Details.
        await notice.getByRole("button", { name: "Hook failure details" }).click();
        const panel = page.getByRole("dialog", { name: "Hook failure details" });
        await expect(
          panel
            .locator("dt", { hasText: "Consecutive failures" })
            .locator("xpath=following-sibling::dd[1]"),
        ).toHaveText(String(failures));
        await expect(
          panel.getByRole("button", { name: "Troubleshoot this hook in a new chat" }),
        ).toBeVisible();
      }
    }

    await page.setViewportSize({ width: 1280, height: 844 });
    await expect(page.getByTestId("hook-health-notice")).toHaveCSS("display", "flex");
  });

  test("aggregates failures, recovers, dismisses one episode, and re-arms", async ({
    page,
    request,
  }) => {
    let current = healthy();
    await mockHookStream(page, () => current);
    const conversation = await createConversationViaAPIWithDetails(request, "echo: hook health");

    let dismissAttempts = 0;
    await page.route("**/api/hooks/end-of-turn/dismiss", async (route) => {
      expect(route.request().postDataJSON()).toEqual({ episode_id: current.episode_id });
      dismissAttempts += 1;
      if (dismissAttempts === 1) {
        await route.fulfill({ status: 500, body: "failed" });
        return;
      }
      current = { ...current, revision: current.revision + 1, dismissed: true };
      await route.fulfill({ json: current });
    });

    await page.goto(`/c/${conversation.slug}`);
    const notice = page.getByTestId("hook-health-notice");
    await expect(notice).toHaveCount(0);
    current = failed();
    await page.reload();
    await expect(notice).toBeVisible({ timeout: 30000 });
    await expect(page.getByTestId("hook-health-title")).toHaveText("Hook end-of-turn failed");
    await expectFailures(page, 1);

    current = failed({ revision: 2, failures: 111 });
    await page.reload();
    await expect(notice).toBeVisible({ timeout: 30000 });
    await expectFailures(page, 111);
    await expect(page.getByTestId("hook-health-notice")).toHaveCount(1);

    current = healthy(3);
    await page.reload();
    await expect(notice).toHaveCount(0, { timeout: 30000 });
    current = failed({ episode_id: 2, revision: 1, failures: 1 });
    await page.reload();
    await expect(notice).toBeVisible({ timeout: 30000 });
    await expectFailures(page, 1);

    // The warning is global, not attached to the current conversation.
    const other = await createConversationViaAPIWithDetails(request, "echo: another chat");
    await page.goto(`/c/${other.slug}`);
    await expect(notice).toBeVisible();

    await page.getByTestId("hook-health-dismiss").click();
    await expect(notice).toBeVisible();
    await expect.poll(() => dismissAttempts).toBe(1);
    await page.getByTestId("hook-health-dismiss").click();
    await expect.poll(() => dismissAttempts).toBe(2);
    await expect(notice).toHaveCount(0);

    await page.reload();
    await expect(notice).toHaveCount(0);
    current = failed({ episode_id: 2, revision: 4, failures: 2, dismissed: true });
    await page.reload();
    await expect(notice).toHaveCount(0);
    current = healthy(5);
    await page.reload();
    await expect(notice).toHaveCount(0);
    current = failed({ episode_id: 3, revision: 1, failures: 1 });
    await page.reload();
    await expect(page.getByTestId("hook-health-notice")).toBeVisible({ timeout: 30000 });
    await expectFailures(page, 1);
  });

  test("troubleshooting opens an unsent draft; a failed request keeps the current composer", async ({
    page,
    request,
  }) => {
    const status = failed({
      conversation_id: "affected-conversation",
      failures: 2,
    });
    await mockHookStream(page, () => status);
    const conversation = await createConversationViaAPIWithDetails(request, "echo: diagnose hook");
    const sentRequests: string[] = [];
    page.on("request", (req) => {
      if (req.method() === "POST") sentRequests.push(new URL(req.url()).pathname);
    });

    await page.route("**/api/conversations/draft", async (route) => {
      await route.fulfill({
        status: 500,
        contentType: "text/plain",
        body: "draft creation failed",
      });
    });
    await page.goto(`/c/${conversation.slug}`);
    const notice = page.getByTestId("hook-health-notice");
    await expect(notice).toBeVisible({ timeout: 30000 });
    const input = page.getByTestId("message-input");
    await input.fill("keep my current unsent note");
    await troubleshoot(page);
    await expect(notice).toBeVisible();
    await expect(input).toHaveValue("keep my current unsent note");
    // The failure is an alert in Details, which stays open with focus on the
    // button the user pressed.
    const panel = page.getByRole("dialog", { name: "Hook failure details" });
    await expect(panel.getByRole("alert")).toContainText("draft creation failed");
    await expect(panel).toBeVisible();
    await expect(
      panel.getByRole("button", { name: "Troubleshoot this hook in a new chat" }),
    ).toBeFocused();

    await page.unroute("**/api/conversations/draft");
    let draftBody = "";
    await page.route("**/api/conversations/draft", async (route) => {
      draftBody = route.request().postData() ?? "";
      await route.fallback();
    });
    await troubleshoot(page);
    await expect.poll(() => draftBody).not.toBe("");
    const safePrompt = (JSON.parse(draftBody) as { draft?: string }).draft ?? "";
    expect(safePrompt).toContain("end-of-turn");
    expect(safePrompt).toContain("Consecutive failed invocations: 2");
    expect(safePrompt).toContain("Latest failure (UTC): 2026-11-14T23:00:00Z");
    expect(safePrompt).toContain("Latest affected conversation ID: affected-conversation");
    expect(safePrompt).toMatch(/read-only|inspect/i);
    expect(safePrompt).toMatch(/redact|secret/i);
    expect(safePrompt).not.toMatch(/stderr|credential-value|webhook-token/i);
    await expect(page).not.toHaveURL(`/c/${conversation.slug}`);
    // The diagnosis waits in the new draft's composer; nothing is sent.
    await expect(input).toHaveValue(/Diagnose Shelley's failing local end-of-turn hook/, {
      timeout: 30000,
    });
    expect(sentRequests.some((path) => path === "/api/conversations/new")).toBe(false);
    expect(sentRequests.some((path) => /\/chat$/.test(path))).toBe(false);
    await page.goto(`/c/${conversation.slug}`);
    await expect(input).toHaveValue("keep my current unsent note");
  });

  test("speaks each failure episode once", async ({ page }) => {
    const spoken = await captureSpeech(page);
    let current = failed();
    const connections = await mockHookStream(page, () => current);

    await page.goto("/");
    await expect(page.getByTestId("hook-health-notice")).toBeVisible({ timeout: 30000 });
    // Reconnects re-send the episode, with a new count; it is not re-spoken.
    current = failed({ revision: 2, failures: 3 });
    const seen = connections.count;
    await expect.poll(() => connections.count, { timeout: 30000 }).toBeGreaterThan(seen + 1);
    expect(await spoken()).toEqual([{ text: "Hook end-of-turn failed", politeness: "polite" }]);

    current = failed({ episode_id: 2, revision: 3 });
    await expect.poll(spoken, { timeout: 30000 }).toHaveLength(2);
  });

  test.describe("on a desktop", () => {
    test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

    test("Details take focus and give it back; troubleshooting focuses the new draft", async ({
      page,
    }) => {
      await captureSpeech(page);
      const spoken = () =>
        page.evaluate(() =>
          ((window as Window & { spoken?: { text: string }[] }).spoken ?? []).map((a) => a.text),
        );
      await mockHookStream(page, () => failed({ failures: 3 }));
      await page.goto("/new");

      const details = page.getByRole("button", { name: "Hook failure details" });
      await expect(details).toBeVisible({ timeout: 30000 });
      await expect(details).toHaveAttribute("aria-expanded", "false");
      await details.focus();
      await page.keyboard.press("Enter");
      const panel = page.getByRole("dialog", { name: "Hook failure details" });
      await expect(details).toHaveAttribute("aria-expanded", "true");
      await expect(panel.getByRole("button", { name: "Close details" })).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(panel).toBeHidden();
      await expect(details).toBeFocused();

      await troubleshoot(page);
      await expect(panel).toBeHidden();
      const input = page.getByTestId("message-input");
      await expect(input).toHaveValue(/Diagnose Shelley's failing local end-of-turn hook/, {
        timeout: 30000,
      });
      await expect(input).toBeFocused();
      await expect
        .poll(spoken)
        .toContain("New draft opened with a message to edit. Nothing was sent.");
    });

    test("names its dismiss button and returns focus to the composer", async ({ page }) => {
      let current = failed();
      await mockHookStream(page, () => current);
      let attempts = 0;
      await page.route("**/api/hooks/end-of-turn/dismiss", async (route) => {
        if (++attempts === 1) {
          await route.fulfill({ status: 500, contentType: "text/plain", body: "failed" });
          return;
        }
        current = failed({ revision: 2, dismissed: true });
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(current),
        });
      });

      await page.goto("/");
      const dismiss = page.getByRole("button", { name: "Dismiss hook failure notice" });
      await expect(dismiss).toBeVisible({ timeout: 30000 });
      await dismiss.focus();
      // A failed dismiss leaves focus on the button.
      await page.keyboard.press("Enter");
      await expect.poll(() => attempts).toBe(1);
      await expect(dismiss).toHaveAttribute("aria-disabled", "false");
      await expect(dismiss).toBeFocused();

      await page.keyboard.press("Enter");
      await expect(page.getByTestId("hook-health-notice")).toHaveCount(0);
      await expect(page.getByTestId("message-input")).toBeFocused();
    });

    test("focus in open Details goes to the composer when the failure clears", async ({ page }) => {
      let current = failed();
      const connections = await mockHookStream(page, () => current);
      await page.goto("/");
      const details = page.getByRole("button", { name: "Hook failure details" });
      await expect(details).toBeVisible({ timeout: 30000 });
      await details.click();
      const panel = page.getByRole("dialog", { name: "Hook failure details" });
      await expect(panel.getByRole("button", { name: "Close details" })).toBeFocused();

      current = healthy(2);
      const seen = connections.count;
      await expect.poll(() => connections.count, { timeout: 30000 }).toBeGreaterThan(seen);
      await expect(page.getByTestId("hook-health-notice")).toHaveCount(0, { timeout: 30000 });
      await expect(page.getByTestId("message-input")).toBeFocused();
    });
  });
});
