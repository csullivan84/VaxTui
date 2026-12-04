import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import {
  createConversationViaAPIWithDetails,
  selectWorkspace,
  testWorkingDirectory,
} from "./helpers";

// Secrets (server/secrets.go): what VoiceOver hears of the composer's
// "Captured on send" row, "Don't capture", and a pill's way into the
// Secrets modal and back. Each token is new, so a retry finds none stored,
// and built here, so the source holds no key-shaped literal.
const token = (tag: string) =>
  "ghp_" +
  `${tag}${Date.now().toString(36)}${Math.random().toString(36).slice(2)}secretVALUE0123456789`.slice(
    0,
    36,
  );

test.beforeEach(async ({ page, request }) => {
  // Another spec's workspace, its temp directory since removed, would
  // otherwise be the newest and refuse every send.
  await selectWorkspace(page, request, testWorkingDirectory());
  await page.addInitScript(() => {
    const heard: string[] = [];
    (window as unknown as { heard: string[] }).heard = heard;
    window.addEventListener("shelley:a11y-announce", (e) =>
      heard.push((e as CustomEvent<{ text: string }>).detail.text),
    );
  });
});

function heard(page: Page): Promise<string[]> {
  return page.evaluate(() => (window as unknown as { heard: string[] }).heard);
}

async function detected(page: Page, action: () => Promise<void>) {
  const answer = page.waitForResponse((r) => r.url().endsWith("/api/secrets/detect"));
  await action();
  await answer;
}

test("the row is announced once per finding, and Don't capture sends the text as typed", async ({
  page,
}) => {
  const value = token("KEPT");
  const bodies: string[] = [];
  page.on("request", (r) => {
    if (!r.url().endsWith("/api/secrets/detect")) bodies.push(r.postData() ?? "");
  });
  await page.goto("/new");
  const input = page.getByTestId("message-input");
  await detected(page, () => input.fill(`echo: kept ${value}`));

  const row = page.getByRole("group", { name: "Secrets in this message" });
  await expect(row).toContainText("Captured on send");
  await expect(
    row.getByRole("button", { name: "GitHub PAT: select it in the message" }),
  ).toBeVisible();
  await expect
    .poll(() => heard(page))
    .toContainEqual(
      expect.stringMatching(/^Secret found: GitHub PAT\. It will be captured on send\./),
    );

  // More typing re-checks the text, but the finding is the same: no repeat.
  await input.press("End");
  await detected(page, () => input.pressSequentially(" now"));
  expect((await heard(page)).filter((t) => t.startsWith("Secret found")).length).toBe(1);
  expect((await heard(page)).join("\n")).not.toContain(value);

  // A draft that holds a finding stays in this tab: not in localStorage, and
  // not sent to the server as a draft.
  const stored = await page.evaluate(() => Object.values(localStorage).join("\n"));
  expect(stored).not.toContain(value);
  expect(bodies.join("\n")).not.toContain(value);
  expect((await heard(page)).filter((t) => t.startsWith("Secret found")).length).toBe(1);

  const dontCapture = row.getByRole("button", { name: "Don't capture" });
  await expect(dontCapture).toHaveAttribute("aria-pressed", "false");
  await dontCapture.click();
  await expect(dontCapture).toHaveAttribute("aria-pressed", "true");
  await expect(row).toContainText("Sent as text");
  await expect.poll(() => heard(page)).toContain("Will send as typed.");

  await page.getByTestId("send-button").click();
  await expect(page.locator(".message-user").getByText(value).first()).toBeVisible();
  await expect(page.locator(".secret-pill")).toHaveCount(0);
  expect(await heard(page)).not.toContainEqual(expect.stringMatching(/secrets? captured/));
});

test("a ! command runs in a terminal as typed on every route, and VoiceOver hears it isn't captured", async ({
  page,
  request,
}) => {
  const value = token("TERM");
  const chats: string[] = [];
  page.on("request", (r) => {
    if (r.method() === "POST" && /\/chat$/.test(new URL(r.url()).pathname))
      chats.push(r.postData() ?? "");
  });
  const { slug } = await createConversationViaAPIWithDetails(request, "echo: term seed");
  await page.goto(`/c/${slug}`);
  const input = page.getByTestId("message-input");
  // A working agent offers the queue route, which would post to the chat API.
  await input.fill("delay: 15");
  await page.getByTestId("send-button").click();
  await expect(page.getByTestId("agent-thinking")).toBeVisible({ timeout: 30000 });

  await detected(page, () => input.fill(`!echo ${value}`));
  await expect(page.getByRole("group", { name: "Secrets in this message" })).toHaveCount(0);
  await expect
    .poll(() => heard(page))
    .toContain(
      "Secret found in a ! command: GitHub PAT. The command runs as typed; it is not captured.",
    );
  expect(await heard(page)).not.toContainEqual(expect.stringMatching(/^Secret found: /));

  await page.getByTestId("send-options-button").click();
  await page.getByTestId("queue-option").click();
  await expect(page.locator(".terminal-panel-tab")).toHaveCount(1);
  await expect(input).toHaveValue("");
  expect(chats.join("\n")).not.toContain(value);
  expect(await heard(page)).not.toContainEqual(
    expect.stringMatching(/^\d+ secrets? captured\.$|^Message queued/),
  );
});

test("Don't capture says when an edited key will be captured again, and only then", async ({
  page,
}) => {
  const value = token("EDIT");
  const edited = value.slice(0, -1) + (value.endsWith("x") ? "y" : "x");
  const capture = async () =>
    (await heard(page)).filter((t) => t === "Will capture on send.").length;
  await page.goto("/new");
  const input = page.getByTestId("message-input");
  await detected(page, () => input.fill(`echo: edit ${value}`));
  const row = page.getByRole("group", { name: "Secrets in this message" });
  const dontCapture = row.getByRole("button", { name: "Don't capture" });
  await dontCapture.click();
  await expect.poll(() => heard(page)).toContain("Will send as typed.");

  // Typing elsewhere keeps the choice, silently.
  await input.press("End");
  await detected(page, () => input.pressSequentially(" more"));
  await expect(dontCapture).toHaveAttribute("aria-pressed", "true");
  expect(await capture()).toBe(0);

  // A changed key is a new finding: it will be captured, and VoiceOver hears so.
  await detected(page, () => input.fill(`echo: edit ${edited} more`));
  await expect(dontCapture).toHaveAttribute("aria-pressed", "false");
  await expect.poll(capture).toBe(1);

  // Pressing it on and off says each once.
  await dontCapture.click();
  await dontCapture.click();
  await expect.poll(capture).toBe(2);
  expect((await heard(page)).filter((t) => t === "Will send as typed.").length).toBe(2);
});

function checked(page: Page, text: string) {
  return page.waitForResponse(
    (r) =>
      r.url().endsWith("/api/secrets/detect") &&
      JSON.parse(r.request().postData() ?? "{}").text === text,
  );
}

test("a value typed into a mark is never saved, and the draft keeps the rest", async ({ page }) => {
  const value = `Tr0${Math.random().toString(36).slice(2, 10)}`;
  const sent: string[] = [];
  page.on("request", (r) => {
    if (!r.url().endsWith("/api/secrets/detect")) sent.push(r.postData() ?? "");
  });
  const stored = () => page.evaluate(() => Object.values(localStorage).join("\n"));
  await page.goto("/new");
  const input = page.getByTestId("message-input");
  await input.click();

  // Unclosed, the server finds nothing in it yet.
  const open = `note {{secret:db=${value}`;
  let answer = checked(page, open);
  await input.pressSequentially(`note {{secret:db=${value}`);
  await answer;
  expect(await stored()).not.toContain(value);
  expect(sent.join("\n")).not.toContain(value);

  // Closed, and typed on: the draft saved is the text without the mark.
  const full = `${open}}} later`;
  answer = checked(page, full);
  // The draft saved without the mark, not the check of the text.
  const saved = page.waitForResponse(
    (r) =>
      !r.url().endsWith("/api/secrets/detect") && (r.request().postData() ?? "").includes("later"),
  );
  await input.pressSequentially("}} later");
  await answer;
  await saved;
  await expect.poll(stored).toContain("note  later");
  expect(await stored()).not.toContain(value);
  expect(sent.join("\n")).not.toContain(value);
  // Its echo leaves the composer's text as it is.
  await page.waitForTimeout(500);
  await expect(input).toHaveValue(full);
  expect(sent.join("\n")).not.toContain(value);
});

test("a key typed key by key is taken back out of the saved draft once found", async ({ page }) => {
  const value = token("TYPED");
  const stored = () => page.evaluate(() => Object.values(localStorage).join("\n"));
  await page.goto("/new");
  const input = page.getByTestId("message-input");
  await input.click();
  const text = `echo: typed ${value}`;
  const answer = checked(page, text);
  await input.pressSequentially(text);
  await answer;
  await expect.poll(stored).not.toContain(value.slice(0, 12));
  expect(await stored()).toContain("echo: typed ");
  await expect(input).toHaveValue(text);
});

async function conversationJSON(page: Page, request: APIRequestContext): Promise<string> {
  const slug = decodeURIComponent(new URL(page.url()).pathname.replace(/^\/c\//, ""));
  const conversation = await (await request.get(`/api/conversation-by-slug/${slug}`)).json();
  const resp = await request.get(`/api/conversation/${conversation.conversation_id}`);
  return JSON.stringify(await resp.json());
}

test("a captured secret becomes a pill that opens the Secrets modal on its row and gets focus back", async ({
  page,
  request,
}) => {
  const value = token("PILL");
  await page.goto("/new");
  const input = page.getByTestId("message-input");
  await detected(page, () => input.fill(`echo: pill ${value}`));
  await expect(page.getByRole("group", { name: "Secrets in this message" })).toBeVisible();
  await page.getByTestId("send-button").click();
  await expect.poll(() => heard(page)).toContain("1 secret captured.");

  const pill = page.locator(".message-user").getByRole("button", { name: /^Secret github-pat-/ });
  await expect(pill).toHaveAttribute("aria-haspopup", "dialog");
  await expect(page.getByText(value)).toHaveCount(0);
  const id = (await pill.getAttribute("data-secret-id"))!;

  await pill.focus();
  await page.keyboard.press("Enter");
  const dialog = page.getByRole("dialog", { name: "Secrets" });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("rowheader", { name: id })).toBeFocused();

  // Show puts the value in the row below and says so; it never says the value.
  await dialog.locator(`tr[data-row="${id}"]`).getByRole("button", { name: "Show" }).click();
  await expect(dialog.getByText(value)).toBeVisible();
  await expect.poll(() => heard(page)).toContain(`Secret ${id} shown in the row below.`);
  expect((await heard(page)).join("\n")).not.toContain(value);

  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(pill).toBeFocused();

  // The agent reads it as the marker tells it to: `shelley secret ID` is on
  // its PATH and prints a file holding the value, whose output comes back
  // to the model as the marker again.
  const marker = `shelley secret ${id} prints the path of a file holding it`;
  const markers = async () => (await conversationJSON(page, request)).split(marker).length - 1;
  const before = await markers();
  await input.fill(`bash: cat "$(shelley secret ${id})"`);
  await page.getByTestId("send-button").click();
  await expect.poll(markers).toBeGreaterThan(before);
  const json = await conversationJSON(page, request);
  expect(json).not.toContain(value);
  expect(json).not.toMatch(/command not found|No such file|expired or was deleted/);
});

// In-app, as the drawer would: the command palette's conversation search.
async function openConversation(page: Page, slug: string) {
  await page.keyboard.press("ControlOrMeta+k");
  await page.getByRole("combobox", { name: "Search commands and conversations" }).fill(slug);
  await page
    .getByRole("option", { name: new RegExp(slug) })
    .first()
    .click();
  await expect(page).toHaveURL(new RegExp(`/c/${slug}$`));
}

test("held text stays in the tab across conversation switches, and sent text doesn't come back", async ({
  page,
  request,
}) => {
  const value = token("HOLD");
  const a = await createConversationViaAPIWithDetails(request, "echo: held a");
  const b = await createConversationViaAPIWithDetails(request, "echo: held b");
  await page.goto(`/c/${a.slug}`);
  const input = page.getByTestId("message-input");
  const text = `echo: held ${value}`;
  await detected(page, () => input.fill(text));
  await expect(page.getByRole("group", { name: "Secrets in this message" })).toBeVisible();

  await openConversation(page, b.slug);
  await expect(input).toHaveValue("");
  await openConversation(page, a.slug);
  await expect(input).toHaveValue(text);
  const stored = await page.evaluate(() => Object.values(localStorage).join("\n"));
  expect(stored).not.toContain(value);

  await page.getByTestId("send-button").click();
  await expect(input).toHaveValue("");
  await openConversation(page, b.slug);
  await openConversation(page, a.slug);
  await expect(input).toHaveValue("");
});
