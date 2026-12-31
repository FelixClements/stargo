import { expect, type Page, test } from "@playwright/test";
import { expectToFit, finishAccount, linkInEmail, openAs } from "./sign-in";

const invite = (page: Page, email: string, role: string) =>
  linkInEmail(page, email, async () => {
    await page.getByLabel("Email address").fill(email);
    await page.getByLabel("Role", { exact: true }).selectOption(role);
    await page.getByRole("button", { name: "Send invitation" }).click();
  });

const everythingStored = (page: Page) => page.evaluate(() => JSON.stringify([sessionStorage, localStorage, window.location.href]));

test("an owner invites people, changes their role and removes them", async ({ browser }) => {
  const now = Date.now();
  const ada = await openAs(browser, "Ada Admin");
  ada.on("dialog", (dialog) => dialog.accept());
  await ada.getByRole("link", { name: "Team" }).click();
  await ada.getByLabel("Name of the new team").fill(`Garden ${now}`);
  await ada.getByRole("button", { name: "Make team" }).click();
  await expect(ada.getByText(`Team: Garden ${now}. Your role: owner.`)).toBeVisible();
  const team = new URL(ada.url()).pathname;
  await ada.getByRole("link", { name: "Team" }).click();
  await expectToFit(ada);

  // Somebody new makes an account with the invitation, and is only in this team.
  const email = `nora.${now}@example.com`;
  const nora = await (await browser.newContext()).newPage();
  await nora.goto(await invite(ada, email, "Member"));
  await expect(nora.getByText(`Ada Admin invites ${email} to the team Garden ${now}, as member.`)).toBeVisible();
  await expectToFit(nora);
  await finishAccount(nora, "Nora", "Make account and join");
  await expect(nora.getByText(`Team: Garden ${now}. Your role: member.`)).toBeVisible();
  await expect(nora.getByLabel("Team")).toHaveCount(0);
  await nora.getByRole("link", { name: "Team" }).click();
  await expect(nora.getByRole("cell", { name: "Nora (you)" })).toBeVisible();
  await expect(nora.getByRole("button", { name: "Send invitation" })).toHaveCount(0);

  await ada.reload();
  await ada.getByLabel("Role of Nora").selectOption("Manager");
  await expect(ada.getByLabel("Role of Nora")).toBeEnabled();
  await nora.reload();
  await expect(nora.getByRole("button", { name: "Send invitation" })).toBeVisible();
  await expectToFit(nora);

  // The last owner cannot leave.
  await ada.getByRole("button", { name: "Leave the team" }).click();
  await expect(ada.getByText("A team needs an owner. Make somebody else owner first.")).toBeVisible();

  await ada.getByRole("button", { name: "Remove Nora" }).click();
  await expect(ada.getByRole("cell", { name: "Nora" })).toHaveCount(0);
  await nora.goto(team);
  await expect(nora.getByText("This team does not exist, or you are not in it.")).toBeVisible();
  await nora.goto("/");
  await expect(nora.getByRole("heading", { name: "You are not in a team yet" })).toBeVisible();
  await expectToFit(nora);

  await ada.getByLabel("Name of this team").fill(`Orchard ${now}`);
  await ada.getByRole("button", { name: "Save name" }).click();
  await expect(ada.getByRole("heading", { name: `Orchard ${now}` })).toBeVisible();
  await expect(ada.getByRole("button", { name: "Delete team" })).toBeDisabled();
  await ada.getByLabel("This deletes the team").fill(`Orchard ${now}`);
  await ada.getByRole("button", { name: "Delete team" }).click();
  await expect(ada.getByRole("heading", { name: "Welcome" })).toBeVisible();
  await expect(ada.getByLabel("Team")).toHaveCount(0);
});

test("somebody with an account signs in to join, and then has two teams", async ({ browser }) => {
  const ada = await openAs(browser, "Ada Admin");
  const uma = await openAs(browser, "Uma User");
  await expect(uma.getByLabel("Team")).toHaveCount(0);
  await uma.goto(ada.url());
  await expect(uma.getByText("This team does not exist, or you are not in it.")).toBeVisible();
  await uma.goto("/");

  await ada.getByRole("link", { name: "Team" }).click();
  const withdrawn = await invite(ada, "uma.user@example.com", "Owner");
  await ada.getByRole("button", { name: "Withdraw uma.user@example.com" }).click();
  await expect(ada.getByText("uma.user@example.com")).toHaveCount(0);
  await uma.goto(withdrawn);
  await expect(uma.getByText("This invitation does not work any more.")).toBeVisible();
  // Nothing of the secret stays behind.
  expect(await uma.evaluate(() => window.location.href)).toBe("http://localhost:4100/invitation");
  expect(await everythingStored(uma)).not.toContain(withdrawn.split("#")[1]);
  await expectToFit(uma);

  const link = await invite(ada, "uma.user@example.com", "Member");
  // Somebody else with this link cannot use it.
  await ada.goto(link);
  await ada.getByRole("button", { name: "Join the team" }).click();
  await expect(ada.getByText("This invitation is for uma.user@example.com.")).toBeVisible();

  await uma.getByRole("link", { name: "Go to the app" }).click();
  await uma.getByRole("button", { name: "Sign out" }).click();
  // The app goes there by itself. That would stop a page that opens at the same moment.
  await expect(uma.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await uma.goto(withdrawn);
  await expect(uma.getByText("This invitation does not work any more.")).toBeVisible();
  // Another link in the same tab.
  await uma.goto(link);
  await uma.getByRole("button", { name: "Sign in to join" }).click();
  await uma.getByLabel("Email address").fill("uma.user@example.com");
  await uma.getByLabel("Password").fill("a long password for tests");
  await uma.getByRole("button", { name: "Sign in", exact: true }).click();
  await uma.getByRole("button", { name: "Join the team" }).click();
  await expect(uma.getByText("Team: Ada Admin. Your role: member.")).toBeVisible();
  expect(await everythingStored(uma)).not.toContain(link.split("#")[1]);

  await uma.getByLabel("Team").selectOption("Uma User");
  await expect(uma.getByText("Team: Uma User. Your role: owner.")).toBeVisible();
  await uma.getByLabel("Team").selectOption("Ada Admin");
  await expect(uma.getByText("Team: Ada Admin. Your role: member.")).toBeVisible();
  await expectToFit(uma);

  await uma.getByRole("link", { name: "Team" }).click();
  uma.on("dialog", (dialog) => dialog.accept());
  await uma.getByRole("button", { name: "Leave the team" }).click();
  await expect(uma.getByText("Team: Uma User. Your role: owner.")).toBeVisible();
});
