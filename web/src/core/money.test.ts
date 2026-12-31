import { expect, test } from "vitest";
import { formatMoney, moneyInput, moneyPattern, parseMoney } from "./money";

test.each([
  ["9", 900],
  ["9.5", 950],
  ["9,50", 950],
  [" 0.05 ", 5],
  ["1.15", 115],
  ["4.35", 435],
  ["1999999.99", 199999999],
])("reads %s as %i cents", (text, cents) => {
  expect(text).toMatch(new RegExp(`^${moneyPattern}$`));
  expect(parseMoney(text)).toBe(cents);
  expect(parseMoney(moneyInput(cents))).toBe(cents);
});

test.each(["", "-1", "1.234", "1.234,50", "abc"])("refuses %j", (text) => {
  expect(text).not.toMatch(new RegExp(`^${moneyPattern}$`));
});

test("shows cents", () => {
  expect(formatMoney(2547)).toContain("25.47");
});
