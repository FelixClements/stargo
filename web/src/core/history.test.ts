import { expect, test } from "vitest";
import { show, tell } from "./history";

test("shows values as the pages do", () => {
  expect(show("unit_price_cents", 2547)).toContain("25.47");
  expect(show("discount_percent", 15)).toBe("15%");
  expect(show("note", "")).toBe("nothing");
  expect(show("name", null)).toBe("nothing");
  expect(show("is_paid", false)).toBe("no");
  expect(show("quantity", 0)).toBe("0");
});

test("tells what happened in the words of the app", () => {
  const file = { field: "file", before: null, after: "manual.txt", hidden: false };
  expect(tell({ table: "item_files", action: "created", changes: [file] })).toBe("added the file “manual.txt”");
  expect(tell({ table: "item_files", action: "deleted", changes: [{ ...file, before: "manual.txt", after: null }] })).toBe("deleted the file “manual.txt”");
  expect(tell({ table: "invoice_lines", action: "changed", recordName: "Paint", changes: [] })).toBe("changed the invoice line “Paint”");
  expect(tell({ table: "documents", action: "created", recordName: "Contract", changes: [file] })).toBe("added the document “Contract”");
  const secret = { field: "file", hidden: true };
  expect(tell({ table: "scans", action: "created", changes: [secret] })).toBe("added a file");
  expect(tell({ table: "addresses", action: "created", changes: [] })).toBe("added an address");
  expect(tell({ table: "companies", action: "deleted", changes: [] })).toBe("deleted a company");
});
