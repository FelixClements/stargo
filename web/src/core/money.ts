const format = new Intl.NumberFormat(undefined, { style: "currency", currency: "EUR" });

/** Shows an amount in whole cents. */
export function formatMoney(cents: number) {
  return format.format(cents / 100);
}

/** What people may type as an amount: 9, 9.5 or 9,50. For the `pattern` of an input. */
export const moneyPattern = String.raw`\s*\d{1,9}([.,]\d{1,2})?\s*`;

/** Turns what somebody typed into whole cents, without rounding on the way. */
export function parseMoney(text: string) {
  const [whole = "", part = ""] = text.trim().split(/[.,]/);
  return Number(whole) * 100 + Number(part.padEnd(2, "0"));
}

/** Shows an amount in an input, such as 9.50. */
export function moneyInput(cents: number) {
  return `${Math.trunc(cents / 100)}.${String(cents % 100).padStart(2, "0")}`;
}
