import { expect, type Page, test } from "@playwright/test";
import { addressOf, emailsTo, expectToFit, forgetProofs, linkInEmail, openAs, password, signIn, signInAs, signInThere } from "./sign-in";

const openAccount = async (page: Page) => {
  await page.getByTitle("Your account").click();
  await expect(page.getByRole("heading", { name: "Your account", exact: true })).toBeVisible();
};

test("somebody changes their name, address and password, and deletes the account", async ({ page, browser }) => {
  const name = `Pia ${Date.now()}`;
  const [address, another] = [addressOf(name), `new.${addressOf(name)}`];
  await signInAs(page, name);
  page.on("dialog", (dialog) => dialog.accept());
  await openAccount(page);
  await expectToFit(page);

  await page.getByLabel("Your name").fill("Pia Peters");
  await page.getByRole("button", { name: "Save name" }).click();
  await expect(page.getByTitle("Your account")).toHaveText("Pia Peters");

  const background = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const light = await background();
  await page.getByLabel("Light or dark").selectOption("Dark");
  await expect.poll(background).not.toBe(light);
  await page.reload();
  await expect(page.getByLabel("Light or dark")).toHaveValue("dark");
  expect(await background()).not.toBe(light);
  await expectToFit(page);

  // Another device, which is then signed out from here.
  const other = await openAs(browser, name);
  await page.reload();
  await page.getByRole("button", { name: /^Sign out .* on / }).click();
  await expect(page.getByRole("button", { name: "Sign out everywhere else" })).toHaveCount(0);
  await other.reload();
  await expect(other.getByRole("heading", { name: "Sign in" })).toBeVisible();

  // An open session is not enough for what follows.
  forgetProofs();
  await page.reload();
  await expect(page.getByRole("heading", { name: "First show that it is you" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Send link" })).toHaveCount(0);
  await expectToFit(page);
  await page.getByLabel("Your password").fill("not the password");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByText("The password is not right.")).toBeVisible();
  await page.getByLabel("Your password").fill(password);
  await page.getByRole("button", { name: "Continue" }).click();

  const link = await linkInEmail(page, another, async () => {
    await page.getByLabel("New email address").fill(another);
    await page.getByRole("button", { name: "Send link" }).click();
    await expect(page.getByText(`We sent an email to ${another}.`)).toBeVisible();
  });
  await page.goto(link);
  await expect(page.getByText(`From now on, you sign in with ${another}`)).toBeVisible();
  await expectToFit(page);
  await page.getByRole("button", { name: "Use this address" }).click();
  await expect(page.getByText(`Your address is ${another}.`)).toBeVisible();
  // The old address hears about it.
  await expect.poll(async () => (await emailsTo(page, address, "another email address")).messages_count, { timeout: 10_000 }).toBe(1);

  await page.getByLabel("New password").fill("quite another password");
  await page.getByRole("button", { name: "Save password" }).click();
  await expect(page.getByText("Saved. You are signed out everywhere else.")).toBeVisible();
  await signIn(other, address, "quite another password");
  await expect(other.getByText("The email address or the password is not right.")).toBeVisible();
  await signIn(other, another, "quite another password");
  await expect(other.getByRole("heading", { name: "Welcome, Pia Peters" })).toBeVisible();

  await expect(page.getByText(`Nobody else is in ${name}. So this also deletes this team with all data.`)).toBeVisible();
  const remove = page.getByRole("button", { name: "Delete my account" });
  await expect(remove).toBeDisabled();
  await page.getByLabel("This deletes your account for good.").fill(another);
  await remove.click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await signIn(page, another, "quite another password");
  await expect(page.getByText("The email address or the password is not right.")).toBeVisible();
});

test("somebody with single sign-on adds a password, disconnects, connects again and removes the password", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Continue with single sign-on" }).click();
  await signInThere(page, "user@example.com");
  page.on("dialog", (dialog) => dialog.accept());
  await openAccount(page);
  await expect(page.getByText("It is the only way to sign in to this account.")).toBeVisible();

  forgetProofs();
  await page.reload();
  await page.getByRole("button", { name: "Sign in again with single sign-on" }).click();
  await signInThere(page, "user@example.com");

  const email = `uma.${Date.now()}@example.com`;
  const link = await linkInEmail(page, email, async () => {
    await page.getByLabel("Email address").fill(email);
    await page.getByRole("button", { name: "Send link" }).click();
  });
  await page.goto(link);
  await page.getByLabel("Password").fill(password);
  await expectToFit(page);
  await page.getByRole("button", { name: "Save password" }).click();

  await page.getByRole("button", { name: "Disconnect" }).click();
  await page.getByRole("button", { name: "Connect single sign-on" }).click();
  await signInThere(page, "user@example.com");
  await expect(page.getByText("At the sign-in service you are")).toContainText("user@example.com");
  await expectToFit(page);
  // Nothing is connected before the answer.
  await expect(page.getByRole("button", { name: "Disconnect" })).toHaveCount(0);
  await page.getByRole("button", { name: "Yes, that is me" }).click();
  await expect(page.getByRole("button", { name: "Disconnect" })).toBeVisible();

  await page.getByRole("button", { name: "Remove password" }).click();
  await expect(page.getByText("It is the only way to sign in to this account.")).toBeVisible();
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await signIn(page, email, password);
  await expect(page.getByText("The email address or the password is not right.")).toBeVisible();
});
