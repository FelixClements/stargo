import { type Browser, expect, type Page } from "@playwright/test";

const password = "a long password for tests";
const mail = "http://localhost:8025/api/v1";

const addressOf = (name: string) => `${name.toLowerCase().replaceAll(" ", ".")}@example.com`;

/** Opens the app in a browser of its own, as somebody with this name. */
export async function openAs(browser: Browser, name: string): Promise<Page> {
  const page = await browser.newPage();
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

/** Does something that sends an email, and returns the link in that email. */
export async function linkInEmail(page: Page, to: string, act: () => Promise<unknown>): Promise<string> {
  const find = async () => (await page.request.get(`${mail}/search?query=${encodeURIComponent(`to:"${to}"`)}`)).json();
  const before = (await find()).messages_count;
  await act();
  let id = "";
  await expect(async () => {
    const found = await find();
    expect(found.messages_count).toBeGreaterThan(before);
    id = found.messages[0].ID;
  }).toPass({ timeout: 10_000 });
  const { Text } = await (await page.request.get(`${mail}/message/${id}`)).json();
  const link = /http:\S+#\S+/.exec(Text)?.[0];
  expect(link, `a link in: ${Text}`).toBeTruthy();
  return link ?? "";
}

/** Only a table may be wider than the screen, because it scrolls by itself. */
export async function expectToFit(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
}
