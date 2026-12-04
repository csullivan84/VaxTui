import { expect, test, type Page } from "@playwright/test";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createConversationViaAPIWithDetails, withTempDir } from "./helpers";

const prefix = "Use the following skills: `draft-review`.\n\n";

// Opens a started conversation whose prompt lists one skill, ready to pick it.
async function openConversation(
  page: Page,
  request: Parameters<typeof createConversationViaAPIWithDetails>[0],
  cwd: string,
) {
  const dir = join(cwd, ".skills", "draft-review");
  mkdirSync(dir, { recursive: true });
  writeFileSync(
    join(dir, "SKILL.md"),
    "---\nname: draft-review\ndescription: Review a draft for clarity\n---\nRead the draft.\n",
  );
  const created = await createConversationViaAPIWithDetails(request, "echo: fixture", { cwd });
  await page.goto(`/c/${created.slug}`);
  return created.conversationId;
}

async function pickSkill(page: Page) {
  const input = page.getByTestId("message-input");
  await input.fill("/skills draft");
  await page.getByTestId("skill-picker").getByRole("option").first().click();
  await expect(page.getByTestId("skill-chip")).toContainText("draft-review");
  return input;
}

async function mockMcpTools(page: Page) {
  await page.route("**/api/mcp/servers", (route) =>
    route.fulfill({ json: [{ name: "web" }, { name: "library" }, { name: "locked" }] }),
  );
  await page.route("**/api/mcp/servers/*/tools", (route) => {
    const server = new URL(route.request().url()).pathname.split("/").at(-2);
    if (server === "locked")
      return route.fulfill({ status: 401, body: "Log in to locked" });
    return route.fulfill({
      json: {
        tools: [{
          name: "search",
          description: `Search ${server} sources`,
          inputSchema: {
            properties: { query: { type: "string", description: "Search terms" } },
            required: ["query"],
          },
        }],
      },
    });
  });
}

// Records what the app hands its screen reader announcer, from page load on.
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

// A catalog where two sources claim "dup", so it can't be chosen.
async function mockCollidingSkills(page: Page) {
  await page.route("**/api/mcp/servers", (route) => route.fulfill({ json: [] }));
  await page.route(
    (url) => url.pathname === "/api/skills",
    (route) =>
      route.fulfill({
        json: {
          skills: [
            {
              name: "dup",
              description: "A skill two sources define",
              activate: "",
              source_path: "/one/dup/SKILL.md",
              shadowed_sources: ["/two/dup/SKILL.md"],
              unavailable: true,
            },
          ],
        },
      }),
  );
}

test.describe("desktop", () => {
  test.use({ viewport: { width: 1280, height: 800 } });

  test("choosing a skill adds a chip, clears /skills and sends nothing", async ({
    page,
    request,
  }) => {
    await withTempDir("shelley-skills-", async (cwd) => {
      await openConversation(page, request, cwd);
      const sent: string[] = [];
      // Messages only: opening the conversation also posts that it was read.
      page.on("request", (req) => {
        if (req.method() === "POST" && new URL(req.url()).pathname.endsWith("/chat")) {
          sent.push(req.url());
        }
      });
      const input = await pickSkill(page);
      await expect(input).toHaveValue("");
      await expect(page.getByTestId("skill-picker")).toBeHidden();
      expect(sent).toEqual([]);
    });
  });

  test("the chip can be removed", async ({ page, request }) => {
    await withTempDir("shelley-skills-", async (cwd) => {
      await openConversation(page, request, cwd);
      await pickSkill(page);
      await page.getByRole("button", { name: "Remove skill draft-review" }).click();
      await expect(page.getByTestId("skill-chip")).toHaveCount(0);
    });
  });

  test("sending carries the skill and the stored message has the prefix", async ({
    page,
    request,
  }) => {
    await withTempDir("shelley-skills-", async (cwd) => {
      const id = await openConversation(page, request, cwd);
      const input = await pickSkill(page);
      await input.fill("echo: please review");
      const posted = page.waitForRequest(
        (req) =>
          req.method() === "POST" && new URL(req.url()).pathname === `/api/conversation/${id}/chat`,
      );
      await page.getByTestId("send-button").click();
      expect((await posted).postDataJSON()).toMatchObject({
        message: "echo: please review",
        skills: ["draft-review"],
      });
      await expect(page.getByTestId("skill-chip")).toHaveCount(0);
      await expect(page.getByText("Use the following skills:")).toBeVisible();
      const state = await (await request.get(`/api/conversation/${id}`)).json();
      const stored = state.messages
        .filter((m: { type: string }) => m.type === "user")
        .map((m: { llm_data: string }) => JSON.parse(m.llm_data).Content[0].Text);
      expect(stored.at(-1)).toBe(prefix + "echo: please review");
    });
  });

  test("MCP tools show short names, server badges, schemas and partial errors, and send the exact tool", async ({ page, request }) => {
    await withTempDir("shelley-mcp-skills-", async (cwd) => {
      await mockMcpTools(page);
      const id = await openConversation(page, request, cwd);
      const input = page.getByTestId("message-input");
      await input.fill("/skills search");
      const picker = page.getByTestId("skill-picker");
      const options = picker.getByRole("option");
      await expect(options).toHaveCount(2);
      await expect(options.first().locator(".truncate")).toHaveText("search");
      await expect(options.first().locator(".skill-mcp-badge")).toHaveText("web");
      await expect(options.last().locator(".skill-mcp-badge")).toHaveText("library");
      await expect(picker.locator(".skill-picker-warning")).toContainText("locked");
      await expect(picker.locator(".skill-mcp-parameters")).toContainText("query");
      await expect(picker.locator(".skill-mcp-parameters")).toContainText("required");
      await expect(picker.locator(".skill-mcp-activate")).toContainText("'web.search'");
      await options.first().click();
      const chip = page.getByTestId("skill-chip");
      await expect(chip.locator(".skill-chip-label")).toHaveText("search");
      await expect(chip.locator(".skill-mcp-badge")).toHaveText("web");
      await expect(chip.getByRole("button", { name: "Remove tool search from web", exact: true })).toBeVisible();
      await input.fill("echo: find sources");
      const posted = page.waitForRequest((req) =>
        req.method() === "POST" && new URL(req.url()).pathname === `/api/conversation/${id}/chat`,
      );
      await page.getByTestId("send-button").click();
      const payload = (await posted).postDataJSON();
      expect(payload.skills).toEqual([]);
      expect(payload.message).toMatch(/^echo: find sources\n\nUse the MCP tool "web.search"/);
      await expect(chip).toHaveCount(0);
      await expect(page.locator(".message-user").last()).toContainText('Use the MCP tool "web.search"');
    });
  });

  test("MCP tool options name their server and required input, and attaching says so", async ({
    page,
    request,
  }) => {
    await withTempDir("shelley-mcp-skills-", async (cwd) => {
      const spoken = await captureSpeech(page);
      await mockMcpTools(page);
      await openConversation(page, request, cwd);
      await page.getByTestId("message-input").fill("/skills search");
      const picker = page.getByTestId("skill-picker");
      await expect(
        picker.getByRole("option", {
          name: "search, tool from web: Search web sources. Required: query.",
          exact: true,
        }),
      ).toBeVisible();
      await page.keyboard.press("Enter");
      await expect(page.getByTestId("skill-chip")).toHaveCount(1);
      await expect.poll(spoken).toContain("Tool search from web attached.");
      await page.getByRole("button", { name: "Remove tool search from web", exact: true }).click();
      await expect.poll(spoken).toContain("Tool search from web removed.");
    });
  });

  test("an unavailable skill says why and is not attached", async ({ page, request }) => {
    await withTempDir("shelley-skills-", async (cwd) => {
      const spoken = await captureSpeech(page);
      await mockCollidingSkills(page);
      await openConversation(page, request, cwd);
      await page.getByTestId("message-input").fill("/skills dup");
      const option = page.getByTestId("skill-picker").getByRole("option", {
        name: "dup, Unavailable: multiple sources have this name. A skill two sources define",
        exact: true,
      });
      await expect(option).toBeVisible();
      await page.keyboard.press("Enter");
      await expect.poll(spoken).toContain("dup: Unavailable: multiple sources have this name.");
      await expect(page.getByTestId("skill-chip")).toHaveCount(0);
    });
  });

  // Touch devices keep focus off the composer, so its soft keyboard stays down.
  test.describe("without touch", () => {
    test.use({ isMobile: false, hasTouch: false });

    test("the skill source notice's details take focus and give it back", async ({
      page,
      request,
    }) => {
      await withTempDir("shelley-skills-", async (cwd) => {
        await mockCollidingSkills(page);
        await openConversation(page, request, cwd);
        const details = page.getByRole("button", { name: "Skill source details" });
        await expect(details).toHaveAttribute("aria-expanded", "false");
        await details.focus();
        await page.keyboard.press("Enter");
        const panel = page.getByRole("dialog", { name: "Skill sources" });
        await expect(panel).toContainText("/two/dup/SKILL.md");
        await expect(details).toHaveAttribute("aria-expanded", "true");
        await expect(panel.locator(":focus")).toHaveCount(1);
        await page.keyboard.press("Escape");
        await expect(panel).toBeHidden();
        await expect(details).toBeFocused();

        await page.getByRole("button", { name: "Dismiss skill notice" }).click();
        await expect(details).toHaveCount(0);
        await expect(page.getByTestId("message-input")).toBeFocused();
      });
    });
  });
});

// The fork's mobile sheet is a dialog, so focus moves into it, onto its search.
test("mobile skill sheet takes focus on its search field", async ({ page, request }) => {
  await withTempDir("shelley-skills-", async (cwd) => {
    await openConversation(page, request, cwd);
    await page.getByTestId("message-input").fill("/skills draft-review");
    const picker = page.getByTestId("skill-picker");
    await expect(picker.getByRole("option")).toHaveCount(1);
    await expect(picker.getByRole("searchbox", { name: "Find a skill" })).toBeFocused();
    await picker.getByRole("button", { name: "Close skills" }).click();
    await expect(picker).toBeHidden();
  });
});

test("mobile MCP tools remain distinct by badge and can both be selected", async ({ page, request }) => {
  await withTempDir("shelley-mcp-skills-", async (cwd) => {
    await mockMcpTools(page);
    await openConversation(page, request, cwd);
    const input = page.getByTestId("message-input");
    for (const server of ["web", "library"]) {
      await input.fill(`/skills ${server} search`);
      const picker = page.getByTestId("skill-picker");
      await expect(picker.getByRole("option")).toHaveCount(1);
      await expect(picker.locator(".skill-mcp-badge")).toHaveText(server);
      await expect(picker.locator(".skill-picker-description")).toHaveText(`Search ${server} sources`);
      await picker.getByRole("option").click();
    }
    await expect(page.getByTestId("skill-chip")).toHaveCount(2);
    await expect(page.getByTestId("skill-chip").locator(".skill-mcp-badge")).toHaveText(["web", "library"]);
  });
});
