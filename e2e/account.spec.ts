import { expect, type Page, test } from "@playwright/test";
import { addressOf, emailsTo, expectGoodPage, forgetProofs, linkInEmail, openAs, openMenu, password, signIn, signInAs, signInThere } from "./sign-in";

const openAccount = async (page: Page) => {
  await openMenu(page);
  await page.getByTitle("Your account").click();
  await expect(page.getByRole("heading", { name: "Your account", exact: true })).toBeVisible();
};

test("somebody changes their name, address and password, and deletes the account", async ({ page, browser }) => {
  const name = `Pia ${Date.now()}`;
  const [address, another] = [addressOf(name), `new.${addressOf(name)}`];
  await signInAs(page, name);
  await openAccount(page);
  await expectGoodPage(page);

  await page.getByLabel("Your name").fill("Pia Peters");
  await page.getByRole("button", { name: "Save name" }).click();
  await expect(page.getByTitle("Your account")).toHaveText("Pia Peters");
  await expect(page.getByLabel("Your name")).toHaveValue("Pia Peters");

  const background = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const light = await background();
  await page.getByLabel("Light or dark").selectOption("Dark");
  await expect.poll(background).not.toBe(light);
  await page.reload();
  await expect(page.getByLabel("Light or dark")).toHaveValue("dark");
  expect(await background()).not.toBe(light);
  await expectGoodPage(page);

  // Another device, which is then signed out from here.
  const other = await openAs(browser, name);
  await page.reload();
  await page.getByRole("button", { name: "Sign out everywhere else" }).click();
  await expect(page.getByRole("button", { name: "Sign out everywhere else" })).toHaveCount(0);
  await other.reload();
  await expect(other.getByRole("heading", { name: "Sign in" })).toBeVisible();

  // An open session is not enough for what follows.
  forgetProofs();
  await page.reload();
  await expect(page.getByRole("heading", { name: "First show that it is you" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Send link" })).toHaveCount(0);
  await expectGoodPage(page);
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
  await expectGoodPage(page);
  await page.getByRole("button", { name: "Use this address" }).click();
  await expect(page.getByText(`Your address is ${another}.`)).toBeVisible();
  // The old address hears about it.
  await expect.poll(async () => (await emailsTo(page, address, "another email address")).messages_count, { timeout: 10_000 }).toBe(1);

  await page.getByLabel("New password").fill("quite another password");
  await page.getByRole("button", { name: "Save password" }).click();
  await expect(page.getByText("Password saved. You are signed out everywhere else.", { exact: true })).toBeVisible();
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

test("somebody with single sign-on shows again who they are, and deletes the account", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Continue with single sign-on" }).click();
  await signInThere(page, "user@example.com");
  await openAccount(page);
  await expect(page.getByText("That comes from single sign-on, so change it there.")).toBeVisible();

  forgetProofs();
  await page.reload();
  await expect(page.getByRole("heading", { name: "First show that it is you" })).toBeVisible();
  await expect(page.getByLabel("Your password")).toHaveCount(0);
  await page.getByRole("button", { name: "Sign in again with single sign-on" }).click();
  await signInThere(page, "user@example.com");

  // This account never gets another way to sign in.
  await expect(page.getByRole("heading", { name: "Delete your account" })).toBeVisible();
  await expect(page.getByLabel(/address|assword/)).toHaveCount(0);
  await expect(page.getByText("Signing in with single sign-on afterwards makes a new, empty account.")).toBeVisible();
  await expectGoodPage(page);
  await page.getByLabel("This deletes your account for good.").fill("user@example.com");
  await page.getByRole("button", { name: "Delete my account" }).click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
});

test("a tab that still shows somebody else starts again", async ({ page }) => {
  await signInAs(page, "Tess Tab");
  const other = await page.context().newPage();
  await signInAs(other, "Tom Tab");
  await expect(page.getByTitle("Your account")).toHaveText("Tess Tab");
  await page.evaluate(() => window.dispatchEvent(new Event("visibilitychange")));
  await expect(page.getByTitle("Your account")).toHaveText("Tom Tab");
});
