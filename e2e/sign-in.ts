import type { Page } from "@playwright/test";

/** Signs in through the test sign-in service, as a real user does. See dev/dex.yaml. */
export async function signInAs(page: Page, name: "admin" | "user") {
  await page.goto("/");
  await page.getByLabel(/email/i).or(page.locator("#login")).first().fill(`${name}@example.com`);
  await page.locator("#password").fill("password");
  await page.locator("#submit-login").click();
  await page.getByRole("heading", { name: "Welcome" }).waitFor();
}
