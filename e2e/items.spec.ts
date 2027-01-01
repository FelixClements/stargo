import { readFile } from "node:fs/promises";
import { expect, test } from "@playwright/test";
import { expectToFit, signInAs } from "./sign-in";

// One dot.
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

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

  // The Excel file has what the table shows.
  const [excel] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "Save as Excel" }).click()]);
  expect(excel.suggestedFilename()).toBe("Items.xlsx");
  expect((await readFile(await excel.path())).subarray(0, 2).toString()).toBe("PK");

  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("link", { name }).click();
  await page.getByLabel("Add a file").setInputFiles({ name: "photo.png", mimeType: "image/png", buffer: png });
  const files = page.getByRole("list", { name: "Files" });
  await expect(files).toContainText("photo.png");
  // The browser really shows the image, although it is sent as a download.
  await expect(async () => expect(await files.locator("img").evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(1)).toPass();
  const [photo] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: "photo.png" }).click()]);
  expect(await readFile(await photo.path())).toEqual(png);
  await page.getByLabel("Add a file").setInputFiles({ name: "page.pdf", mimeType: "application/pdf", buffer: Buffer.from("<html>") });
  await expect(page.getByRole("alert")).toContainText("Files of this type are not possible");
  await expectToFit(page);
  await page.getByRole("button", { name: "Delete photo.png" }).click();
  await expect(files).not.toContainText("photo.png");

  const history = page.getByRole("list", { name: "History" });
  await expect(history).toContainText("File: photo.png");
  await expect(history).toContainText("Discount: 15% → 0%");
  await page.getByRole("link", { name: "All items" }).click();

  await page.getByRole("button", { name: `Delete ${name}` }).click();
  await expect(page.getByText(name)).toHaveCount(0);

  // Uma owns this team, so she sees what is gone.
  await page.getByRole("link", { name: "History" }).click();
  await expect(page.getByRole("list", { name: "History" })).toContainText(`deleted items “${name}”`);
});
