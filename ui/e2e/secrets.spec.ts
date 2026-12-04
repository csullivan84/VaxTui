import { expect, test, type Page } from "@playwright/test";
import { testWorkingDirectory } from "./helpers";

// Secrets (server/secrets.go): what VoiceOver hears of the composer's
// "Captured on send" row, "Don't capture", and a pill's way into the
// Secrets modal and back. Split, so the source holds no key-shaped literal.
const token = (tag: string) => "ghp_" + `${tag}secretVALUE0123456789abcdefABCDE`.slice(0, 36);

test.beforeEach(async ({ page }) => {
  await page.addInitScript((cwd) => {
    localStorage.setItem("shelley_selected_cwd", cwd);
    const heard: string[] = [];
    (window as unknown as { heard: string[] }).heard = heard;
    window.addEventListener("shelley:a11y-announce", (e) =>
      heard.push((e as CustomEvent<{ text: string }>).detail.text),
    );
  }, testWorkingDirectory());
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

test("a captured secret becomes a pill that opens the Secrets modal on its row and gets focus back", async ({
  page,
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
});
