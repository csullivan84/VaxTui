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
