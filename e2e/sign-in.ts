import { execFileSync } from "node:child_process";
import AxeBuilder from "@axe-core/playwright";
import { type Browser, expect, type Page } from "@playwright/test";

export const password = "a long password for tests";
const mail = "http://localhost:8025/api/v1";

export const addressOf = (name: string) => `${name.toLowerCase().replaceAll(" ", ".")}@example.com`;

/** Opens the app in a browser of its own, as somebody with this name. */
export async function openAs(browser: Browser, name: string): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await signInAs(page, name);
  return page;
}

/** Signs in with a password. Somebody new first makes an account, with the link in the email. */
export async function signInAs(page: Page, name: string) {
  await page.goto("/sign-in");
  await signIn(page, addressOf(name), password);
  const welcome = page.getByRole("heading", { name: "Welcome" });
  const refused = page.getByText("is not right");
  await welcome.or(refused).waitFor();
  if (await refused.isVisible()) {
    await makeAccount(page, name);
    await welcome.waitFor();
  }
}

export async function signIn(page: Page, email: string, password: string) {
  await page.getByLabel("Email address").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

async function makeAccount(page: Page, name: string) {
  await page.getByRole("link", { name: "Make one" }).click();
  await page.goto(await linkInEmail(page, addressOf(name), () => askForEmail(page, addressOf(name))));
  await finishAccount(page, name, "Make account");
}

export async function askForEmail(page: Page, address: string) {
  // The sign-in page also has a field for the address, so first wait for the right page.
  const send = page.getByRole("button", { name: "Send email" });
  await send.waitFor();
  await page.getByLabel("Email address").fill(address);
  await send.click();
}

/** Fills in the form that a link in an email shows. */
export async function finishAccount(page: Page, name: string, button: string) {
  await page.getByLabel("Your name").fill(name);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: button }).click();
}

/** The emails to an address, with these words in the subject. */
export async function emailsTo(page: Page, to: string, subject = "") {
  const query = encodeURIComponent(`to:"${to}"${subject && ` subject:"${subject}"`}`);
  return (await page.request.get(`${mail}/search?query=${query}`)).json();
}

/** Does something that sends an email, and returns the link in that email. */
export async function linkInEmail(page: Page, to: string, act: () => Promise<unknown>): Promise<string> {
  const before = (await emailsTo(page, to)).messages_count;
  await act();
  let id = "";
  await expect(async () => {
    const found = await emailsTo(page, to);
    expect(found.messages_count).toBeGreaterThan(before);
    id = found.messages[0].ID;
  }).toPass({ timeout: 10_000 });
  const { Text } = await (await page.request.get(`${mail}/message/${id}`)).json();
  const link = /http:\S+#\S+/.exec(Text)?.[0];
  expect(link, `a link in: ${Text}`).toBeTruthy();
  return link ?? "";
}

/** Signs in at the test sign-in service, which has `admin@example.com` and `user@example.com`. */
export async function signInThere(page: Page, email: string) {
  await page.locator("#login").fill(email);
  await page.locator("#password").fill("password");
  await page.locator("#submit-login").click();
}

/** Makes every sign-in one of long ago, so important changes ask again who is there. */
export function forgetProofs() {
  const change = ["psql", "-qU", "postgres", "e2e", "-c", "UPDATE sessions SET proven_at = 'epoch'"];
  execFileSync("docker", ["compose", "-f", "../compose.dev.yaml", "exec", "-T", "postgres", ...change]);
}

/** The page fits on the screen, and somebody who cannot see or use a mouse can use it. In light and in dark. */
export async function expectGoodPage(page: Page) {
  await page.locator("h1").waitFor({ state: "attached" });
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  for (const colorScheme of ["dark", "light"] as const) {
    await page.emulateMedia({ colorScheme });
    // Buttons change colour slowly.
    await page.evaluate(() => Promise.allSettled(document.getAnimations().filter((one) => one instanceof CSSTransition).map((one) => one.finished)));
    const { violations } = await new AxeBuilder({ page }).analyze();
    expect(violations.map(({ help, nodes }) => [colorScheme, help, ...nodes.map(({ html }) => html)])).toEqual([]);
  }
}

/** Goes to a page of the menu, which is behind a button on a phone. */
export async function openFromMenu(page: Page, name: string) {
  await openMenu(page);
  await page.getByRole("link", { name, exact: true }).click();
}

export async function openMenu(page: Page) {
  await page.getByRole("banner").waitFor();
  const menu = page.getByRole("button", { name: "Menu", expanded: false });
  if (await menu.isVisible()) {
    await menu.click();
  }
}

/** Does something that first asks whether somebody is sure. */
export async function confirm(page: Page, name: string) {
  await page.getByRole("button", { name, exact: true }).click();
  await page.getByRole("dialog").getByRole("button").last().click();
}
