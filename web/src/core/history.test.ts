import { expect, test } from "vitest";
import { show } from "./history";

test("shows values as the pages do", () => {
  expect(show("unit_price_cents", 2547)).toContain("25.47");
  expect(show("discount_percent", 15)).toBe("15%");
  expect(show("note", "")).toBe("nothing");
  expect(show("name", null)).toBe("nothing");
  expect(show("is_paid", false)).toBe("no");
  expect(show("quantity", 0)).toBe("0");
});
