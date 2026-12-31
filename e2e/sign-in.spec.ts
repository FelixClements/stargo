import { expect, type Page, test } from "@playwright/test";
import { askForEmail, expectToFit, finishAccount, linkInEmail, signIn, signInAs } from "./sign-in";

/** Fails for example when the Content-Security-Policy refuses a script or a style. */
function problemsOn(page: Page) {
  const problems: string[] = [];
  page.on("console", (message) => message.type() === "error" && !/status of 40[134]/.test(message.text()) && problems.push(message.text()));
  return problems;
}

test("somebody makes an account, signs in, and chooses a new password", async ({ page, browser }) => {
  const problems = problemsOn(page);
  const email = `nora.${Date.now()}@example.com`;
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expectToFit(page);
  await page.getByRole("link", { name: "Make one" }).click();
  const link = await linkInEmail(page, email, async () => {
    await askForEmail(page, email);
    await expect(page.getByRole("heading", { name: "Look at your email" })).toBeVisible();
    await expectToFit(page);
  });
  await page.goto(link);
  await expect(page.getByLabel("Email address")).toHaveValue(email);
  await expectToFit(page);
  // The secret is not in the address, so it is not in the history of the browser either.
  expect(await page.evaluate(() => window.location.href)).toBe("http://localhost:4100/link");
  await page.reload();
  await expect(page.getByText("Open that link again.")).toBeVisible();
  await page.goto(link);
  await finishAccount(page, "Nora", "Make account");
  await expect(page.getByRole("heading", { name: "Welcome, Nora" })).toBeVisible();

  // The link worked once.
  const later = await browser.newPage();
  await later.goto(link);
  await expect(later.getByText("This link does not work any more.")).toBeVisible();
  await expectToFit(later);

  // Forgotten, on another device. The first one is signed out.
  await later.getByRole("link", { name: "Back to signing in" }).click();
  await signIn(later, email, "not the password");
  await expect(later.getByText("The email address or the password is not right.")).toBeVisible();
  await later.getByRole("link", { name: "Forgot your password?" }).click();
  await later.goto(await linkInEmail(later, email, () => askForEmail(later, email)));
  await later.getByLabel("Password").fill("quite another password");
  await later.getByRole("button", { name: "Save password" }).click();
  await expect(later.getByRole("heading", { name: "Welcome, Nora" })).toBeVisible();

  const team = new URL(page.url()).pathname;
  await page.goto(`${team}/team`);
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await signIn(page, email, "quite another password");
  // Back to the page that asked to sign in.
  await expect(page.getByRole("cell", { name: "Nora (you)" })).toBeVisible();
  expect(problems).toEqual([]);

  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  expect((await page.request.get("/api/v1/me")).status()).toBe(401);
});

test("a link to another website does not work after signing in", async ({ page }) => {
  await signInAs(page, "Uma User");
  for (const next of ["//evil.example/", "/.//evil.example/"]) {
    await page.goto(`/sign-in?next=${next}`);
    await signIn(page, "uma.user@example.com", "a long password for tests");
    await expect(page.getByRole("heading", { name: "Welcome" })).toBeVisible();
    expect(new URL(page.url()).host).toBe("localhost:4100");
  }
});

test("single sign-on returns to the app", async ({ page }) => {
  const problems = problemsOn(page);
  await page.goto("/");
  await page.getByRole("button", { name: "Continue with single sign-on" }).click();
  await page.locator("#login").fill("user@example.com");
  await page.locator("#password").fill("password");
  await page.locator("#submit-login").click();
  await expect(page.getByRole("heading", { name: "Welcome, Uma User" })).toBeVisible();
  expect(problems).toEqual([]);
});
