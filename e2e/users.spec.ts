import { expect, test } from "@playwright/test";
import { addressOf, confirm, expectGoodPage, forgetProofs, openAs, openFromMenu, openMenu, password, signIn, signInThere } from "./sign-in";

test("an administrator finds, blocks and unblocks somebody, and gives and takes rights", async ({ page, browser }) => {
  const name = `Pim ${Date.now()}`;
  const pim = await openAs(browser, name);
  await openMenu(pim);
  await expect(pim.getByRole("link", { name: "Users" })).toHaveCount(0);
  await pim.goto("/users");
  await expect(pim.getByText("You are not allowed to do this")).toBeVisible();

  await page.goto("/");
  await page.getByRole("button", { name: "Continue with single sign-on" }).click();
  await signInThere(page, "admin@example.com");
  await openFromMenu(page, "Users");
  // Their rights come only from single sign-on, so the app can still give its own.
  await page.getByLabel("Search").fill("admin@example.com");
  await page.getByRole("row").filter({ hasText: "(administrator)" }).getByRole("link").click();
  await expect(page.getByText("Administrator, because single sign-on says so.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Make administrator" })).toBeVisible();
  await openFromMenu(page, "Users");
  await page.getByLabel("Search").fill(addressOf(name));
  await expect(page.getByRole("row")).toHaveCount(2);
  await expectGoodPage(page);
  await page.getByRole("link", { name }).click();
  await expect(page.getByText("Signs in with a password")).toBeVisible();
  await expect(page.getByText(`${name} Owner`)).toBeVisible();
  await expectGoodPage(page);

  forgetProofs();
  await page.reload();
  await expect(page.getByRole("heading", { name: "First show that it is you" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Block" })).toHaveCount(0);
  await page.getByRole("button", { name: "Sign in again with single sign-on" }).click();
  await signInThere(page, "admin@example.com");
  await page.goto("/users");
  await page.getByLabel("Search").fill(name);
  await page.getByRole("link", { name }).click();

  await confirm(page, "Block");
  await expect(page.getByText("Blocked, since")).toBeVisible();
  await pim.reload();
  await expect(pim.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await signIn(pim, addressOf(name), password);
  await expect(pim.getByText("This account is blocked. Ask the people who run this app.")).toBeVisible();
  await expectGoodPage(pim);

  await confirm(page, "Unblock");
  await confirm(page, "Make administrator");
  await expect(page.getByText("Administrator.")).toBeVisible();
  await signIn(pim, addressOf(name), password);
  await openFromMenu(pim, "Users");
  await expect(pim.getByRole("heading", { name: "Users" })).toBeVisible();

  await confirm(page, "Take administrator rights away");
  await expect(page.getByText("Not an administrator.")).toBeVisible();
  await pim.reload();
  await expect(pim.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await signIn(pim, addressOf(name), password);
  await expect(pim.getByText("You are not allowed to do this")).toBeVisible();
  await openMenu(pim);
  await expect(pim.getByRole("link", { name: "Users" })).toHaveCount(0);
});
