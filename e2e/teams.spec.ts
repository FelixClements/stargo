import { execFileSync } from "node:child_process";
import { expect, test } from "@playwright/test";
import { expectToFit, openAs } from "./sign-in";

// The team of admin@example.com and the user user@example.com.
const adas = "(SELECT team_id FROM team_members JOIN users ON users.id = user_id WHERE email = 'admin@example.com')";
const uma = "(SELECT id FROM users WHERE email = 'user@example.com')";

function sql(text: string) {
  const compose = ["compose", "-f", "../compose.dev.yaml", "exec", "-T", "postgres"];
  execFileSync("docker", [...compose, "psql", "-qU", "postgres", "-d", "e2e", "-v", "ON_ERROR_STOP=1", "-c", text]);
}

test("somebody in two teams chooses one in the menu", async ({ browser }) => {
  const ada = await openAs(browser, "admin");
  const page = await openAs(browser, "user");
  await expect(page.getByLabel("Team")).toHaveCount(0);
  await page.goto(ada.url());
  await expect(page.getByText("This team does not exist, or you are not in it.")).toBeVisible();

  sql(`INSERT INTO team_members VALUES (${adas}, ${uma}, 'member', now())`);
  await page.goto("/");
  await page.getByLabel("Team").selectOption("Uma User");
  await expect(page.getByText("Team: Uma User. Your role: owner.")).toBeVisible();
  await page.getByLabel("Team").selectOption("Ada Admin");
  await expect(page.getByText("Team: Ada Admin. Your role: member.")).toBeVisible();
  await expectToFit(page);
  expect(page.url()).toBe(ada.url());

  sql(`DELETE FROM team_members WHERE team_id = ${adas} AND user_id = ${uma}`);
  await page.reload();
  await expect(page.getByText("This team does not exist, or you are not in it.")).toBeVisible();
});
