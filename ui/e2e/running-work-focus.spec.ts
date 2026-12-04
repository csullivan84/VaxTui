import { test, expect, type APIRequestContext } from "@playwright/test";
import { createConversationViaAPIWithDetails } from "./helpers";

// Where focus and the unread marker go when running work changes under the
// pointer or the keyboard.

async function stopWork(request: APIRequestContext, conversationIds: string[]) {
  for (const id of conversationIds) {
    const subagents = await (await request.get(`/api/conversation/${id}/subagents`)).json();
    for (const { conversation_id } of subagents ?? []) {
      await request.post(`/api/conversation/${conversation_id}/cancel`);
    }
    const jobs = await (await request.get(`/api/conversation/${id}/background-jobs`)).json();
    for (const { job_id } of jobs ?? []) {
      await request.post(`/api/conversation/${id}/background-jobs/${job_id}/kill`);
    }
  }
}

test("a click that opens a subagent leaves its unread messages unread", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { conversationId, slug } = await createConversationViaAPIWithDetails(
    request,
    "subagent: unreadhelper bash-bg: printf agent-ready; tail -f /dev/null",
  );
  let subagentId: string | undefined;
  try {
    await expect
      .poll(
        async () => {
          const subagents = await (
            await request.get(`/api/conversation/${conversationId}/subagents`)
          ).json();
          subagentId = subagents?.[0]?.conversation_id;
          if (!subagentId) return false;
          const jobs = await (
            await request.get(`/api/conversation/${subagentId}/background-jobs`)
          ).json();
          return jobs.length === 1;
        },
        { timeout: 30000 },
      )
      .toBe(true);

    await page.goto(`/c/${slug}`);
    // Read up to its first message on an earlier visit; the rest is unread.
    await page.evaluate(
      (id) => localStorage.setItem(`shelley-reviewed-seq:${id}`, "1"),
      subagentId!,
    );
    const strip = page.getByLabel("Running work", { exact: true });
    const toggle = strip.getByTestId("running-work-toggle");
    await expect(toggle).toContainText("1 subagent", { timeout: 30000 });
    await toggle.click();
    const open = strip.getByRole("button", {
      name: /^unreadhelper[-0-9]*, subagent, .*Open its conversation$/,
    });
    // Its messages load into the cache while the strip shows it.
    await expect(open).toBeVisible();
    await page.waitForTimeout(500);
    await open.click();
    await expect(page).not.toHaveURL(new RegExp(`/c/${slug}$`));
    await expect(page.getByTestId("message-input")).toBeVisible();
    await page.waitForTimeout(500);
    expect(
      await page.evaluate((id) => localStorage.getItem(`shelley-reviewed-seq:${id}`), subagentId!),
    ).toBe("1");
    await expect(page.getByTestId("resume-unread")).toBeVisible({ timeout: 15000 });
  } finally {
    await stopWork(request, [conversationId, ...(subagentId ? [subagentId] : [])]);
  }
});

async function runPalette(page: import("@playwright/test").Page, title: string) {
  await page.keyboard.press("ControlOrMeta+k");
  await page.locator(".command-palette-input").fill(title);
  await page.keyboard.press("Enter");
}

test("keyboard focus stays in the row when its command is stopped", async ({ page, request }) => {
  const { conversationId, slug } = await createConversationViaAPIWithDetails(
    request,
    "bash-bg: echo ready; sleep 600",
  );
  try {
    await page.goto(`/c/${slug}`);
    await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });
    const strip = page.getByRole("region", { name: "Running work", exact: true });
    const toggle = strip.getByRole("button", { name: "Running work: 1 task", exact: true });
    await expect(toggle).toBeVisible({ timeout: 30000 });
    await runPalette(page, "Go to running work");
    await expect(toggle).toBeFocused();
    await page.keyboard.press("Enter");
    const stop = strip.getByRole("button", { name: "Stop command: echo ready; sleep 600" });
    // Hold the stop request so the button's busy state can be seen: a stop
    // that answers at once takes the button away before it can be checked.
    let release!: () => void;
    const released = new Promise<void>((resolve) => (release = resolve));
    await page.route("**/background-jobs/*/kill", async (route) => {
      await released;
      await route.continue();
    });
    await stop.focus();
    await page.keyboard.press("Enter");
    // Stopping keeps focus on the button; once it leaves, focus is on the
    // row's heading, not the page.
    await expect(stop).toHaveAttribute("aria-disabled", "true");
    await expect(stop).toBeFocused();
    release();
    const row = strip.getByTestId("background-job");
    await expect(row.locator(".running-command-time")).toHaveText("Finished", { timeout: 15000 });
    await expect(stop).toHaveCount(0);
    await expect(row.locator(".running-command-heading")).toBeFocused();
  } finally {
    await stopWork(request, [conversationId]);
  }
});

test("the collapsed strip keeps keyboard focus when the last task ends", async ({
  page,
  request,
}) => {
  const { conversationId, slug } = await createConversationViaAPIWithDetails(
    request,
    "bash-bg: sleep 8",
  );
  try {
    await page.goto(`/c/${slug}`);
    await expect(page.getByTestId("message-input")).toBeVisible({ timeout: 30000 });
    const strip = page.getByRole("region", { name: "Running work", exact: true });
    const toggle = strip.getByTestId("running-work-toggle");
    await expect(toggle).toHaveAccessibleName("Running work: 1 task", { timeout: 30000 });
    await runPalette(page, "Go to running work");
    await expect(toggle).toBeFocused();
    await expect(toggle).toHaveAccessibleName("Running work: nothing still running", {
      timeout: 30000,
    });
    await expect(toggle).toBeFocused();
    // Once focus moves on, the empty strip goes.
    await page.getByTestId("message-input").focus();
    await expect(strip).toHaveCount(0);
  } finally {
    await stopWork(request, [conversationId]);
  }
});
