import { expect, test, type Page } from "@playwright/test";
import { createConversationViaAPIWithDetails } from "./helpers";

// What VoiceOver hears and where focus goes around profiles: the knob's
// profile radios, the profiles dialog's actions, and the settings markers a
// conversation records.
test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false });
test.describe.configure({ mode: "default" });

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

test("profile radios move focus with the arrows and switch only when chosen", async ({
  page,
  request,
}) => {
  const name = `VO pick ${Date.now()}`;
  expect((await request.post("/api/profiles", { data: { name } })).ok()).toBeTruthy();
  const spoken = await captureSpeech(page);
  try {
    await page.goto("/new");
    await page.locator(".model-picker.p-select").click();
    const pills = page.getByTestId("model-picker-profiles");
    const current = pills.getByRole("radio", { checked: true });
    await expect(current).toHaveAttribute("tabindex", "0");
    const currentName = (await current.textContent())!.trim();
    await current.focus();

    // Arrows walk the radios without switching: switching a conversation's
    // profile interrupts its turn.
    const target = pills.getByRole("radio", { name, exact: true });
    for (
      let i = 0;
      i < 20 && !(await target.evaluate((el) => el === document.activeElement));
      i++
    ) {
      await page.keyboard.press("ArrowRight");
    }
    await expect(target).toBeFocused();
    await expect(target).toHaveAttribute("aria-checked", "false");
    await expect(pills.getByRole("radio", { name: currentName, exact: true })).toHaveAttribute(
      "aria-checked",
      "true",
    );

    // Space chooses it, says so, and keeps focus on it.
    await page.keyboard.press("Space");
    await expect(target).toHaveAttribute("aria-checked", "true");
    await expect(target).toBeFocused();
    await expect.poll(spoken).toContain(`Profile ${name}.`);
  } finally {
    await request.delete(`/api/profiles/${encodeURIComponent(name)}`);
    await page.evaluate(() => localStorage.removeItem("shelley.profile"));
  }
});

test("profile actions are named, and deleting asks with focus on the answer", async ({
  page,
  request,
}) => {
  const name = `VO delete ${Date.now()}`;
  expect((await request.post("/api/profiles", { data: { name } })).ok()).toBeTruthy();
  const spoken = await captureSpeech(page);
  try {
    await page.goto("/new");
    await page.locator(".model-picker.p-select").click();
    await page
      .getByTestId("model-picker-profiles")
      .getByRole("button", { name: "Edit profiles" })
      .click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("heading", { name: "Profiles" })).toBeVisible();

    // Every row's buttons say whose they are.
    await expect(dialog.getByRole("button", { name: "Edit Default", exact: true })).toBeVisible();
    const del = dialog.getByRole("button", { name: `Delete ${name}`, exact: true });
    await expect(dialog.getByRole("button", { name: `Make ${name} the default` })).toBeVisible();

    // The question takes focus; Cancel hands it back to Delete.
    await del.click();
    const confirm = dialog.getByRole("button", { name: `Delete “${name}”`, exact: true });
    await expect(confirm).toBeFocused();
    await dialog.getByRole("button", { name: `Cancel, keep ${name}` }).click();
    await expect(del).toBeFocused();

    // Confirmed, the row goes; focus lands on New profile and the deletion is
    // said.
    await del.click();
    await expect(confirm).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(dialog.getByTestId("profile-row").filter({ hasText: name })).toHaveCount(0);
    await expect(dialog.getByRole("button", { name: "New profile" })).toBeFocused();
    await expect.poll(spoken).toContain(`Deleted profile ${name}.`);
  } finally {
    await request.delete(`/api/profiles/${encodeURIComponent(name)}`);
  }
});

test("editing a profile starts in the editor and returns to its row", async ({ page, request }) => {
  const name = `VO edit ${Date.now()}`;
  expect((await request.post("/api/profiles", { data: { name } })).ok()).toBeTruthy();
  const spoken = await captureSpeech(page);
  try {
    await page.goto("/new");
    await page.locator(".model-picker.p-select").click();
    await page
      .getByTestId("model-picker-profiles")
      .getByRole("button", { name: "Edit profiles" })
      .click();
    const dialog = page.getByRole("dialog");
    const edit = dialog.getByRole("button", { name: `Edit ${name}`, exact: true });
    await edit.click();
    await expect(dialog.locator(".modal-title")).toHaveText(`Profile: ${name}`);
    await expect(dialog.locator(".profiles-editor")).toContainText("Model");
    await expect
      .poll(() => page.evaluate(() => !!document.activeElement?.closest(".profiles-editor")))
      .toBe(true);

    // A template problem is described on the textarea, not shouted while
    // typing; leaving the textarea says it.
    await dialog.getByRole("radio", { name: "Custom" }).click();
    const prompt = dialog.getByLabel("System prompt template");
    await prompt.fill("Be brief in {{.WorkingDir}}.");
    await expect(prompt).toHaveAccessibleDescription("Line 1: unknown variable .WorkingDir");
    await expect(dialog.locator('[role="alert"]', { hasText: "unknown variable" })).toHaveCount(0);
    await prompt.blur();
    await expect.poll(spoken).toContain("Template problem. Line 1: unknown variable .WorkingDir");
    await prompt.fill("Be brief in {{.WorkingDirectory}}.");
    await expect(dialog.getByRole("button", { name: "Save" })).toBeEnabled();
    await dialog.getByRole("button", { name: "Save" }).click();

    await expect(dialog.locator(".modal-title")).toHaveText("Profiles");
    await expect(edit).toBeFocused();
    await expect.poll(spoken).toContain(`Saved profile ${name}.`);
  } finally {
    await request.delete(`/api/profiles/${encodeURIComponent(name)}`);
  }
});

test("a settings change is spoken when it arrives, not when the conversation loads", async ({
  page,
  request,
}) => {
  const { conversationId, slug } = await createConversationViaAPIWithDetails(
    request,
    "echo: settings markers",
  );
  const spoken = await captureSpeech(page);
  await page.goto(`/c/${slug}`);
  await expect(page.getByText("settings markers").first()).toBeVisible();

  expect(
    (
      await request.post(`/api/conversation/${conversationId}/settings`, {
        data: { tool_overrides: { browser: "off" } },
      })
    ).ok(),
  ).toBeTruthy();
  const marker = page.getByTestId("message-modelchange").last();
  await expect(marker).toContainText("Tools turned off: browser.");
  await expect.poll(spoken).toContain("Tools turned off: browser.");
  // Its chips are for the eye; the sentence is what the transcript reads.
  await expect(marker.locator(".msg-modelchange-group").first()).toHaveAttribute(
    "aria-hidden",
    "true",
  );
  await expect(marker).not.toHaveAttribute("role", "status");

  // Loading the conversation again says nothing about the old marker; the
  // next change, made after the load, is the first thing said about one.
  await page.reload();
  await expect(page.getByTestId("message-modelchange").last()).toContainText(
    "Tools turned off: browser.",
  );
  expect(
    (
      await request.post(`/api/conversation/${conversationId}/settings`, {
        data: { tool_overrides: {} },
      })
    ).ok(),
  ).toBeTruthy();
  await expect.poll(spoken).toContain("Tools turned on: browser.");
  expect(await spoken()).not.toContain("Tools turned off: browser.");
});

test("a +Profile message is offered as a combobox and its turn is spoken", async ({
  page,
  request,
}) => {
  const name = `VOturn${Date.now()}`;
  expect((await request.post("/api/profiles", { data: { name } })).ok()).toBeTruthy();
  const spoken = await captureSpeech(page);
  try {
    const { slug } = await createConversationViaAPIWithDetails(request, "echo: before the turn");
    await page.goto(`/c/${slug}`);
    await expect(page.getByText("before the turn").first()).toBeVisible();

    // The suggestions belong to the message box, the way skills and files do:
    // focus stays in the text, and the highlighted profile is its active
    // descendant.
    const input = page.getByTestId("message-input");
    await input.fill(`+${name.slice(0, -2)}`);
    const menu = page.getByTestId("profile-menu");
    const option = menu.getByRole("option", { selected: true });
    await expect(option).toContainText(`+${name}`);
    await expect(input).toHaveAttribute("aria-autocomplete", "list");
    await expect(input).toHaveAttribute("aria-controls", (await menu.getAttribute("id"))!);
    await expect(input).toHaveAttribute(
      "aria-activedescendant",
      (await option.getAttribute("id"))!,
    );
    // The message box's own status region counts the suggestions.
    await expect(
      page.locator(".message-input-container [role=status]", {
        hasText: "1 profile for this message.",
      }),
    ).toHaveCount(1);
    await input.press("Enter");
    await expect(input).toHaveValue(`+${name} `);
    await expect(input).toBeFocused();
    await expect
      .poll(spoken)
      .toContain(`This message runs as ${name}; the conversation keeps its settings.`);

    // The turn's start and end are each said once, as they happen.
    await input.pressSequentially("echo: profile turn");
    await input.press("Enter");
    await expect(page.getByText("profile turn").last()).toBeVisible();
    await expect.poll(spoken).toContain(`Running as ${name}.`);
    await expect.poll(spoken).toContainEqual(expect.stringMatching(/^Back to /));
  } finally {
    await request.delete(`/api/profiles/${encodeURIComponent(name)}`);
  }
});

test("keep-warm is off in a new profile and says what it costs", async ({ page, request }) => {
  const name = `VOwarm${Date.now()}`;
  try {
    await page.goto("/new");
    await page.locator(".model-picker.p-select").click();
    await page
      .getByTestId("model-picker-profiles")
      .getByRole("button", { name: "Edit profiles" })
      .click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "New profile" }).click();
    const warm = dialog.getByLabel("Keep the prompt cache warm for (minutes, 0 is off)");
    await expect(warm).toHaveValue("0");
    await expect(warm).toHaveAccessibleDescription(/Costs money/);
    await expect(warm).toHaveAccessibleDescription(/paid request/);

    await dialog.getByLabel("Name").fill(name);
    await warm.fill("20");
    await warm.blur();
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(dialog.locator(".modal-title")).toHaveText("Profiles");
    const saved = await (await request.get("/api/profiles")).json();
    expect(saved.find((p: { name: string }) => p.name === name)?.cache_keep_warm_minutes).toBe(20);
  } finally {
    await request.delete(`/api/profiles/${encodeURIComponent(name)}`);
  }
});

test("saving the composer's settings as a new profile is confirmed aloud", async ({
  page,
  request,
}) => {
  const name = `VOnew${Date.now()}`;
  try {
    await page.goto("/new");
    await page.locator(".model-picker.p-select").click();
    const panel = page.locator(".model-picker-panel");
    await panel.getByTestId("model-picker-tools").getByRole("button", { name: /^Edit/ }).click();
    const dialog = page.getByRole("dialog");
    await dialog
      .getByRole("radiogroup", { name: "browser", exact: true })
      .getByRole("radio", { name: "Off" })
      .click();
    await dialog.getByRole("button", { name: "Apply", exact: true }).click();
    await expect(dialog).toBeHidden();

    await page.locator(".model-picker.p-select").click();
    const changed = panel.getByTestId("model-picker-profile-changed");
    await changed.getByRole("button", { name: "Save as new…" }).click();
    await changed.getByLabel("New profile name").fill(name);
    await changed.getByLabel("New profile name").press("Enter");
    await expect(
      panel.getByTestId("model-picker-profiles").getByRole("radio", { name, exact: true }),
    ).toHaveAttribute("aria-checked", "true");
    // What the live region holds, not only what was sent to it: the switch
    // to the new profile must not replace the confirmation.
    await expect(page.getByTestId("status-announcer")).toHaveText(
      `Saved as profile ${name}; now in use.`,
    );
  } finally {
    await request.delete(`/api/profiles/${encodeURIComponent(name)}`);
    await page.evaluate(() => localStorage.removeItem("shelley.profile"));
  }
});

test("picks the composer kept before profiles survive the first load", async ({ page }) => {
  await page.addInitScript(() => {
    if (!localStorage.getItem("shelley.profileApplied")) {
      localStorage.setItem("shelley.toolOverrides", JSON.stringify({ browser: "off" }));
    }
  });
  await page.goto("/new");
  await page.locator(".model-picker.p-select").click();
  const panel = page.locator(".model-picker-panel");
  await expect(panel.getByTestId("model-picker-tools")).toContainText("browser off");
  await expect(panel.getByTestId("model-picker-profile-changed")).toContainText(
    "Differs from Default: browser off",
  );
  expect(await page.evaluate(() => localStorage.getItem("shelley.profileApplied"))).toBe(
    "Default",
  );
});
