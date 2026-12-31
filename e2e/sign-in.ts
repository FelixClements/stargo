import { type Browser, expect, type Page } from "@playwright/test";

/** Opens the app as a user of the test sign-in service. See dev/dex.yaml. */
export async function openAs(browser: Browser, name: "admin" | "user"): Promise<Page> {
  const page = await browser.newPage();
  await signInAs(page, name);
  return page;
}

export async function signInAs(page: Page, name: "admin" | "user") {
  await page.goto("/");
  await page.getByLabel(/email/i).or(page.locator("#login")).first().fill(`${name}@example.com`);
  await page.locator("#password").fill("password");
  await page.locator("#submit-login").click();
  await page.getByRole("heading", { name: "Welcome" }).waitFor();
}

/** Only a table may be wider than the screen, because it scrolls by itself. */
export async function expectToFit(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
}
