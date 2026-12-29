import { expect, test } from "@playwright/test";
import { signInAs } from "./sign-in";

test("signing in returns to the app, signing out ends the session", async ({ page }) => {
  const problems: string[] = [];
  page.on("console", (message) => message.type() === "error" && problems.push(message.text()));

  await signInAs(page, "user");
  await expect(page.getByText("Uma User").first()).toBeVisible();
  // For example a script or style that the Content-Security-Policy refuses.
  expect(problems.filter((text) => !text.includes("401"))).toEqual([]);

  await page.getByRole("button", { name: "Sign out" }).click();
  await page.locator("#login").waitFor();
  expect((await page.request.get("http://localhost:4100/api/v1/me")).status()).toBe(401);
});
