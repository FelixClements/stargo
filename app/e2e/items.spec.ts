import { expect, test } from "@playwright/test";
import { signInAs } from "./sign-in";

test("a user manages items, and an administrator sees them", async ({ browser }) => {
  const name = `Bicycle ${Date.now()}`;
  const user = await (await browser.newContext()).newPage();
  await signInAs(user, "user");
  await expect(user.getByRole("link", { name: "All items" })).toHaveCount(0);

  await user.getByRole("link", { name: "Items" }).click();
  await user.getByLabel("Name").fill(name);
  await user.getByRole("button", { name: "Add item" }).click();
  await user.getByRole("button", { name: `Edit ${name}` }).click();
  const row = user.getByRole("listitem");
  await row.getByLabel("Note").fill("Blue");
  await row.getByRole("button", { name: "Save" }).click();
  await expect(user.getByText("Blue")).toBeVisible();

  // The background job sent an email to the mail catcher.
  await expect(async () => {
    const mail = await user.request.get(`http://localhost:8025/api/v1/search?query=${encodeURIComponent(`subject:"${name}"`)}`);
    expect((await mail.json()).messages_count).toBe(1);
  }).toPass({ timeout: 10_000 });

  const admin = await (await browser.newContext()).newPage();
  await signInAs(admin, "admin");
  await admin.getByRole("link", { name: "All items" }).click();
  await expect(admin.getByRole("row", { name: new RegExp(`${name}.*user@example.com`) })).toBeVisible();

  user.on("dialog", (dialog) => dialog.accept());
  await user.getByRole("button", { name: `Delete ${name}` }).click();
  await expect(user.getByText(name)).toHaveCount(0);
});
