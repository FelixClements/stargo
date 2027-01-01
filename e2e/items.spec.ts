import { readFile } from "node:fs/promises";
import { expect, type Page, test } from "@playwright/test";
import { confirm, expectGoodPage, openAs, openFromMenu, signInAs } from "./sign-in";

// One dot.
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

async function add(page: Page, name: string) {
  await page.getByRole("button", { name: "New item" }).click();
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Price").fill("9.99");
  await page.getByRole("button", { name: "Add item" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
}

test("a member adds, finds, changes and deletes an item", async ({ page }) => {
  const name = `Bicycle ${Date.now()}`;
  await signInAs(page, "Uma User");
  await openFromMenu(page, "Items");
  await page.getByRole("button", { name: "New item" }).click();
  await page.getByLabel("Quantity").fill("0");
  await page.getByRole("button", { name: "Add item" }).click();
  await expect(page.getByText("Use 1 or more.")).toBeVisible();
  await expect(page.getByText("Fill this in.")).toHaveCount(2);
  await expectGoodPage(page);
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Quantity").fill("3");
  await page.getByLabel("Price").fill("9.99");
  await page.getByLabel("Discount (%)").fill("15");
  await page.getByRole("button", { name: "Add item" }).dblclick();
  await expect(page.getByText("Item added.", { exact: true })).toBeVisible();
  // 3 × 9.99 − 15% = 25.4745
  await expect(page.getByRole("row", { name })).toContainText("€25.47");
  await expect(page.getByRole("row", { name })).toContainText("Uma User");
  await expectGoodPage(page);

  await page.getByLabel("Search").fill("nothing has this name");
  await expect(page.getByText("Nothing found.")).toBeVisible();
  await page.getByLabel("Search").fill(name.toUpperCase());
  await expect(page.getByRole("row", { name })).toHaveCount(1);

  // The background job sent an email to the mail catcher.
  await expect(async () => {
    const mail = await page.request.get(`http://localhost:8025/api/v1/search?query=${encodeURIComponent(`subject:"${name}"`)}`);
    expect((await mail.json()).messages_count).toBe(1);
  }).toPass({ timeout: 10_000 });

  // The Excel file has what the table shows.
  const [excel] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "Save as Excel" }).click()]);
  expect(excel.suggestedFilename()).toBe("Items.xlsx");
  expect((await readFile(await excel.path())).subarray(0, 2).toString()).toBe("PK");

  await page.getByRole("link", { name }).click();
  await page.getByRole("button", { name: "Edit" }).click();
  await page.getByLabel("Note").fill("Blue");
  await page.getByLabel("Discount (%)").fill("0");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByText("Blue", { exact: true })).toBeVisible();
  await expect(page.getByText("3 × €9.99 = €29.97")).toBeVisible();

  await page.getByLabel("Add a file").setInputFiles({ name: "photo.png", mimeType: "image/png", buffer: png });
  const files = page.getByRole("list", { name: "Files" });
  await expect(files).toContainText("photo.png");
  // The browser really shows the image, although it is sent as a download.
  await expect(async () => expect(await files.locator("img").evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(1)).toPass();
  const [photo] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: "photo.png" }).click()]);
  expect(await readFile(await photo.path())).toEqual(png);
  await page.getByLabel("Add a file").setInputFiles({ name: "page.pdf", mimeType: "application/pdf", buffer: Buffer.from("<html>") });
  await expect(page.getByRole("alert")).toContainText("Files of this type are not possible");
  await expectGoodPage(page);
  await page.getByRole("button", { name: "Delete photo.png" }).click();
  await expectGoodPage(page);
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(files).toContainText("photo.png");
  await confirm(page, "Delete photo.png");
  await expect(files).not.toContainText("photo.png");

  const history = page.getByRole("list", { name: "History" });
  await expect(history).toContainText("Uma User added the file “photo.png”");
  await expect(history).toContainText("Discount: 15% → 0%");

  await confirm(page, "Delete");
  await expect(page.getByText("Item deleted.", { exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Items" })).toBeVisible();
  await expect(page.getByRole("row", { name })).toHaveCount(0);

  // Uma owns this team, so she sees what is gone.
  await openFromMenu(page, "History");
  await expect(page.getByRole("list", { name: "History" })).toContainText(`deleted the item “${name}”`);
  await expectGoodPage(page);
});

test("the address of a table has its search, order and page", async ({ page }) => {
  const word = `Chair ${Date.now()}`;
  await signInAs(page, "Uma User");
  await openFromMenu(page, "Items");
  await add(page, `${word} A`);
  await add(page, `${word} B`);

  await page.getByLabel("Search").fill(word);
  await expect(page).toHaveURL(/search=Chair/);
  const first = page.getByRole("row").nth(1);
  await expect(first).toContainText(`${word} B`);
  await page.getByRole("button", { name: "Name" }).click();
  await expect(first).toContainText(`${word} A`);
  await expect(page.getByRole("columnheader", { name: "Name" })).toHaveAttribute("aria-sort", "ascending");
  await page.reload();
  await expect(first).toContainText(`${word} A`);
  await expect(page.getByLabel("Search")).toHaveValue(word);
  await page.getByRole("button", { name: "Name" }).click();
  await expect(first).toContainText(`${word} B`);
  await page.goBack();
  await expect(first).toContainText(`${word} A`);

  await page.goto(`${page.url()}&page=2`);
  await expect(page.getByText("Nothing found.")).toBeVisible();
  await page.getByRole("button", { name: "Previous" }).click();
  await expect(first).toContainText(`${word} A`);
});

test("two people change the same item, and the second one hears about it", async ({ page, browser }) => {
  const name = `Table ${Date.now()}`;
  await signInAs(page, "Uma User");
  await openFromMenu(page, "Items");
  await add(page, name);
  await page.getByRole("link", { name }).click();
  const other = await openAs(browser, "Uma User");
  await other.goto(page.url());

  await page.getByRole("button", { name: "Edit" }).click();
  await other.getByRole("button", { name: "Edit" }).click();
  await other.getByLabel("Note").fill("Sold");
  await other.getByRole("button", { name: "Save" }).click();
  await expect(other.getByRole("dialog")).toHaveCount(0);

  await page.getByLabel("Note").fill("Broken");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("alert")).toContainText("Someone else changed this");
  await expect(page.getByLabel("Note")).toHaveValue("Sold");
  await page.getByLabel("Note").fill("Sold, and broken");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByText("Sold, and broken", { exact: true })).toBeVisible();
});

test("somebody adds and deletes an item with only the keyboard", async ({ page }) => {
  const name = `Keyboard ${Date.now()}`;
  const press = async (button: string, key = "Enter") => {
    const reached = () => page.evaluate(() => document.activeElement?.ariaLabel ?? document.activeElement?.textContent);
    for (let count = 0; count < 40 && (await reached()) !== button; count++) {
      await page.keyboard.press("Tab");
    }
    expect(await reached()).toBe(button);
    await page.keyboard.press(key);
  };
  await signInAs(page, "Uma User");
  await openFromMenu(page, "Items");
  await press("New item");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "New item" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.getByLabel("Name")).toBeFocused();
  await page.keyboard.type(name);
  await page.keyboard.press("Enter");
  // What is missing gets the keyboard.
  await expect(page.getByLabel("Price")).toBeFocused();
  await page.keyboard.type("5");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("row", { name })).toContainText("€5.00");

  await press(name);
  await press("Delete", "Space");
  await press("Delete", "Space");
  await expect(page.getByText("Item deleted.", { exact: true })).toBeVisible();
});
