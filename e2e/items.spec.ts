import { expect, test } from "@playwright/test";
import { expectToFit, signInAs } from "./sign-in";

test("a member adds, changes, finds and deletes an item", async ({ page }) => {
  const name = `Bicycle ${Date.now()}`;
  await signInAs(page, "Uma User");
  await page.getByRole("link", { name: "Items" }).click();
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Quantity").fill("3");
  await page.getByLabel("Price").fill("9.99");
  await page.getByLabel("Discount (%)").fill("15");
  await page.getByRole("button", { name: "Add item" }).click();
  // 3 × 9.99 − 15% = 25.4745
  await expect(page.getByRole("row", { name })).toContainText("25.47");
  await expect(page.getByRole("row", { name })).toContainText("Uma User");
  await expectToFit(page);

  await page.getByRole("button", { name: `Edit ${name}` }).click();
  const form = page.getByRole("row").filter({ has: page.getByRole("button", { name: "Save" }) });
  await form.getByLabel("Note").fill("Blue");
  await form.getByLabel("Discount (%)").fill("0");
  await form.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("row", { name })).toContainText("Blue");
  await expect(page.getByRole("row", { name })).toContainText("29.97");

  await page.getByLabel("Search").fill("nothing has this name");
  await expect(page.getByText("Nothing found.")).toBeVisible();
  await page.getByLabel("Search").fill(name.toUpperCase());

  // The background job sent an email to the mail catcher.
  await expect(async () => {
    const mail = await page.request.get(`http://localhost:8025/api/v1/search?query=${encodeURIComponent(`subject:"${name}"`)}`);
    expect((await mail.json()).messages_count).toBe(1);
  }).toPass({ timeout: 10_000 });

  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: `Delete ${name}` }).click();
  await expect(page.getByText(name)).toHaveCount(0);
});
