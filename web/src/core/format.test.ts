import { expect, test } from "vitest";
import { formatDate, formatMoney, formatNumber, formatTime, moneyInput, moneyPattern, parseMoney, setTimeZone } from "./format";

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

test("shows numbers and amounts in the language of the app", () => {
  expect(formatMoney(123456789)).toBe("€1,234,567.89");
  expect(formatNumber(1234.5)).toBe("1,234.5");
});

test("shows moments in the time zone of the app, not of this computer", () => {
  const newYear = "2025-12-31T23:30:00Z";
  setTimeZone("Europe/Amsterdam");
  expect(formatDate(newYear)).toBe("1 Jan 2026");
  expect(formatTime(newYear)).toBe("1 Jan 2026, 00:30");
  setTimeZone("America/New_York");
  expect(formatDate(newYear)).toBe("31 Dec 2025");
  expect(formatTime(newYear)).toBe("31 Dec 2025, 18:30");
});
