import { test, expect, type Page } from "@playwright/test";

const lowDisk = {
  kind: "disk",
  episode_id: 7,
  revision: 3,
  active: true,
  critical: false,
  dismissed: false,
  available_bytes: 1_600_000_000,
  total_bytes: 79_000_000_000,
  stall_percent: 0,
};

const highMemory = {
  ...lowDisk,
  kind: "memory",
  episode_id: 2,
  revision: 5,
  available_bytes: 1_200_000_000,
  total_bytes: 16_762_000_000,
  stall_percent: 41.7,
};

// mockStream answers every /api/stream2 connection like the server: one frame
// per status from statuses(), then a heartbeat, which completes the resource
// snapshot. The mocked body ends right away, so the client reconnects
// about a second later, and once it knows the conversation list hash the URL
// gains a query string; both must hit the mock, or the real server's statuses
// replace the ones under test.
async function mockStream(page: Page, statuses: () => object[]) {
  const connections = { count: 0 };
  await page.route(
    (url) => url.pathname === "/api/stream2",
    async (route) => {
      connections.count++;
      await route.fulfill({
        status: 200,
        contentType: "text/event-stream",
        body: statuses()
          .map((status) => ({ resource_status: status }))
          .concat({ heartbeat: true })
          .map((frame) => `data: ${JSON.stringify(frame)}\n\n`)
          .join(""),
      });
    },
  );
  return connections;
}

// Records what the app hands its screen reader announcer, from page load on.
async function captureAnnouncements(page: Page) {
  await page.addInitScript(() => {
    const spoken: { text: string; politeness: string }[] = [];
    (window as Window & { spoken?: typeof spoken }).spoken = spoken;
    window.addEventListener("shelley:a11y-announce", (event) => {
      const { text, politeness } = (event as CustomEvent<{ text: string; politeness: string }>)
        .detail;
      spoken.push({ text, politeness });
    });
  });
  return () =>
    page.evaluate(
      () => (window as Window & { spoken?: { text: string; politeness: string }[] }).spoken ?? [],
    );
}

async function forceExeDev(page: Page) {
  await page.addInitScript(() => {
    let init: Record<string, unknown> | undefined;
    Object.defineProperty(window, "__SHELLEY_INIT__", {
      configurable: true,
      get: () => init,
      set: (value) => {
        init = { ...value, is_exe_dev: true, hostname: "myvm.exe.xyz" };
      },
    });
  });
}

test.describe("Resource notices", () => {
  test("shows disk status and dismisses the current episode", async ({ page }) => {
    let current = lowDisk;
    await mockStream(page, () => [current]);

    let dismissedEpisode: number | undefined;
    await page.route("**/api/resources/disk/dismiss", async (route) => {
      dismissedEpisode = route.request().postDataJSON().episode_id;
      current = { ...lowDisk, revision: 4, dismissed: true };
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(current),
      });
    });

    await page.goto("/");

    const notice = page.getByTestId("disk-notice");
    await expect(notice).toBeVisible({ timeout: 30000 });
    await expect(notice).toContainText("Disk space is low");
    await expect(notice).toContainText("1.6 GB remaining");
    await expect(page.getByTestId("disk-notice-title")).toHaveAttribute("role", "status");

    await page.getByTestId("disk-notice-dismiss").click();

    await expect.poll(() => dismissedEpisode).toBe(lowDisk.episode_id);
    await expect(notice).toHaveCount(0);
  });

  test("links disk, not memory, to an exe.dev resize on exe.dev hosts", async ({ page }) => {
    await forceExeDev(page);
    await mockStream(page, () => [lowDisk, highMemory]);

    await page.goto("/");

    const diskLink = page.getByTestId("disk-notice-link");
    await expect(diskLink).toHaveText("Resize disk on exe.dev", { timeout: 30000 });
    await expect(diskLink).toHaveAccessibleName("Resize disk on exe.dev, opens in a new tab");
    await expect(diskLink).toHaveAttribute(
      "href",
      "https://exe.dev/suggest?command=resize%20myvm%20--disk%3D90GB",
    );
    await expect(page.getByTestId("memory-notice")).toBeVisible();
    await expect(page.getByTestId("memory-notice-link")).toHaveCount(0);
  });

  test("announces critical status as an alert", async ({ page }) => {
    await mockStream(page, () => [{ ...lowDisk, critical: true, available_bytes: 400_000_000 }]);

    await page.goto("/");

    const notice = page.getByTestId("disk-notice");
    await expect(notice).toBeVisible({ timeout: 30000 });
    await expect(notice).toContainText("Disk space is critically low");
    await expect(page.getByTestId("disk-notice-title")).toHaveAttribute("role", "alert");
  });

  test("shows memory pressure beside disk and dismisses it alone", async ({ page }) => {
    let memory = highMemory;
    await mockStream(page, () => [lowDisk, memory]);
    let dismissed: string | undefined;
    await page.route("**/api/resources/*/dismiss", async (route) => {
      dismissed = new URL(route.request().url()).pathname;
      memory = { ...highMemory, revision: 6, dismissed: true };
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(memory),
      });
    });

    await page.goto("/");

    const notice = page.getByTestId("memory-notice");
    await expect(notice).toBeVisible({ timeout: 30000 });
    await expect(notice).toContainText("Memory pressure is high");
    await expect(notice).toContainText("1.2 GB available");
    await expect(notice).toContainText("42% stalled");
    await expect(page.getByTestId("memory-notice-title")).toHaveAttribute("role", "status");

    await page.getByTestId("memory-notice-dismiss").click();

    await expect.poll(() => dismissed).toBe("/api/resources/memory/dismiss");
    await expect(notice).toHaveCount(0);
    await expect(page.getByTestId("disk-notice")).toBeVisible();
  });

  test("announces critical memory pressure as an alert", async ({ page }) => {
    await mockStream(page, () => [{ ...highMemory, critical: true, available_bytes: 300_000_000 }]);

    await page.goto("/");

    const notice = page.getByTestId("memory-notice");
    await expect(notice).toBeVisible({ timeout: 30000 });
    await expect(notice).toContainText("Memory pressure is critical");
    await expect(notice).toContainText("300 MB available");
    await expect(page.getByTestId("memory-notice-title")).toHaveAttribute("role", "alert");
  });

  test("drops a notice whose kind a reconnect no longer reports", async ({ page }) => {
    // E.g. a restarted server whose memory monitor could not start.
    let statuses = [lowDisk, highMemory];
    await mockStream(page, () => statuses);

    await page.goto("/");

    await expect(page.getByTestId("memory-notice")).toBeVisible({ timeout: 30000 });
    statuses = [lowDisk];
    await expect(page.getByTestId("memory-notice")).toHaveCount(0, { timeout: 30000 });
    await expect(page.getByTestId("disk-notice")).toBeVisible();
  });

  test("omits the stall share when nothing is stalled", async ({ page }) => {
    // Kernels without PSI report zero, as does memory that is short but not yet contended.
    await mockStream(page, () => [{ ...highMemory, stall_percent: 0.4 }]);

    await page.goto("/");

    const notice = page.getByTestId("memory-notice");
    await expect(notice).toContainText("1.2 GB available", { timeout: 30000 });
    await expect(notice).not.toContainText("stalled");
  });

  test("speaks each episode once, and again when it turns critical", async ({ page }) => {
    const spoken = await captureAnnouncements(page);
    let disk = lowDisk;
    const connections = await mockStream(page, () => [disk]);

    await page.goto("/");

    await expect(page.getByTestId("disk-notice")).toBeVisible({ timeout: 30000 });
    // Each mocked connection ends at once, so the client keeps reconnecting and
    // re-receiving the same snapshot; refreshed numbers must not be re-spoken.
    disk = { ...lowDisk, revision: 4, available_bytes: 1_500_000_000 };
    await expect(page.getByTestId("disk-notice")).toContainText("1.5 GB remaining", {
      timeout: 30000,
    });
    const refreshed = connections.count;
    await expect.poll(() => connections.count, { timeout: 30000 }).toBeGreaterThan(refreshed);
    expect((await spoken()).filter((a) => a.text.startsWith("Disk space"))).toEqual([
      { text: "Disk space is low", politeness: "polite" },
    ]);

    disk = { ...lowDisk, revision: 5, critical: true, available_bytes: 400_000_000 };
    await expect(page.getByTestId("disk-notice")).toContainText("Disk space is critically low", {
      timeout: 30000,
    });
    const escalated = connections.count;
    // The reconnect backoff (1s, 2s, 5s, then 30s) may be at its 30s step.
    await expect.poll(() => connections.count, { timeout: 45000 }).toBeGreaterThan(escalated);
    expect((await spoken()).filter((a) => a.text.startsWith("Disk space"))).toEqual([
      { text: "Disk space is low", politeness: "polite" },
      { text: "Disk space is critically low", politeness: "assertive" },
    ]);
  });

  // Touch devices keep focus off the composer, so its soft keyboard stays down.
  test.describe("on a desktop", () => {
    test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });

    test("names each dismiss button and returns focus to the composer", async ({ page }) => {
      let memory = highMemory;
      await mockStream(page, () => [lowDisk, memory]);
      await page.route("**/api/resources/memory/dismiss", async (route) => {
        memory = { ...highMemory, revision: 6, dismissed: true };
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(memory),
        });
      });

      await page.goto("/");

      const diskDismiss = page.getByRole("button", { name: "Dismiss disk space notice" });
      const memoryDismiss = page.getByRole("button", { name: "Dismiss memory notice" });
      await expect(diskDismiss).toBeVisible({ timeout: 30000 });
      await expect(memoryDismiss).toBeVisible();

      await memoryDismiss.focus();
      await page.keyboard.press("Enter");

      await expect(page.getByTestId("memory-notice")).toHaveCount(0);
      await expect(page.getByTestId("message-input")).toBeFocused();
    });

    test("memory Details take focus and give it back; investigating opens an unsent draft", async ({
      page,
    }) => {
      const spoken = await captureAnnouncements(page);
      await mockStream(page, () => [highMemory]);
      const posts: string[] = [];
      page.on("request", (req) => {
        if (req.method() === "POST") posts.push(new URL(req.url()).pathname);
      });

      await page.goto("/");

      const details = page.getByRole("button", { name: "Memory pressure details" });
      await expect(details).toBeVisible({ timeout: 30000 });
      await expect(details).toHaveAttribute("aria-expanded", "false");
      await details.focus();
      await page.keyboard.press("Enter");
      const panel = page.getByRole("dialog", { name: "Memory usage" });
      await expect(panel).toContainText("1.2 GB");
      await expect(panel).toContainText("42% of the last minute waiting for memory");
      await expect(details).toHaveAttribute("aria-expanded", "true");
      await expect(panel.getByRole("button", { name: "Close details" })).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(panel).toBeHidden();
      await expect(details).toBeFocused();

      // A failed draft keeps the panel open with the reason in an alert.
      await details.click();
      await page.route("**/api/conversations/draft", (route) =>
        route.fulfill({ status: 500, contentType: "text/plain", body: "draft store offline" }),
      );
      await panel.getByRole("button", { name: "Investigate with Shelley" }).click();
      await expect(panel.getByRole("alert")).toContainText("draft store offline");
      await expect(panel).toBeVisible();
      await expect(panel.getByRole("button", { name: "Investigate with Shelley" })).toBeFocused();
      await page.unroute("**/api/conversations/draft");

      await panel.getByRole("button", { name: "Investigate with Shelley" }).click();
      const input = page.getByTestId("message-input");
      await expect(input).toHaveValue(/1\.2 GB of memory available\. Help me inspect memory/, {
        timeout: 30000,
      });
      await expect(input).toBeFocused();
      await expect
        .poll(async () => (await spoken()).map((s) => s.text))
        .toContain("New draft opened with a message to edit. Nothing was sent.");
      expect(posts).toEqual(["/api/conversations/draft", "/api/conversations/draft"]);
    });

    test("focus in open memory Details goes to the composer when the episode ends", async ({
      page,
    }) => {
      let statuses: object[] = [highMemory];
      const connections = await mockStream(page, () => statuses);
      await page.goto("/");

      const details = page.getByRole("button", { name: "Memory pressure details" });
      await expect(details).toBeVisible({ timeout: 30000 });
      await details.click();
      const panel = page.getByRole("dialog", { name: "Memory usage" });
      await expect(panel.getByRole("button", { name: "Close details" })).toBeFocused();

      statuses = [{ ...highMemory, revision: 6, active: false }];
      const seen = connections.count;
      await expect.poll(() => connections.count, { timeout: 30000 }).toBeGreaterThan(seen);
      await expect(page.getByTestId("memory-notice")).toHaveCount(0, { timeout: 30000 });
      await expect(page.getByTestId("message-input")).toBeFocused();
    });

    test("keeps focus on the dismiss button when dismissing fails", async ({ page }) => {
      await mockStream(page, () => [lowDisk]);
      await page.route("**/api/resources/disk/dismiss", (route) =>
        route.fulfill({ status: 500, contentType: "text/plain", body: "disk full" }),
      );

      await page.goto("/");

      const dismiss = page.getByRole("button", { name: "Dismiss disk space notice" });
      await expect(dismiss).toBeVisible({ timeout: 30000 });
      await dismiss.focus();
      await page.keyboard.press("Enter");

      await expect(page.getByTestId("disk-notice")).toBeVisible();
      await expect(dismiss).toBeFocused();
    });
  });
});
