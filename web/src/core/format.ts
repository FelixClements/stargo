// How the app shows dates, numbers and amounts: in the language of web/index.html, which screen
// readers use too, and in the time zone of the server (TIME_ZONE).
const language = document.documentElement.lang || "en-GB";
const currency = "EUR";
let timeZone = "UTC";

export const setTimeZone = (zone: string) => {
  timeZone = zone;
};

/** Such as 31 Jan 2026. */
export const formatDate = (moment: string) => new Date(moment).toLocaleDateString(language, { timeZone, dateStyle: "medium" });

/** Such as 31 Jan 2026, 14:05. */
export const formatTime = (moment: string) => new Date(moment).toLocaleString(language, { timeZone, dateStyle: "medium", timeStyle: "short" });

/** Such as 1,234.5. */
export const formatNumber = (value: number) => value.toLocaleString(language);

/** Shows an amount in whole cents. */
export const formatMoney = (cents: number) => (cents / 100).toLocaleString(language, { style: "currency", currency });

/** What people may type as an amount: 9, 9.5 or 9,50. For the `pattern` of a field. */
export const moneyPattern = String.raw`\s*\d{1,9}([.,]\d{1,2})?\s*`;

/** Turns what somebody typed into whole cents, without rounding on the way. */
export function parseMoney(text: string) {
  const [whole = "", part = ""] = text.trim().split(/[.,]/);
  return Number(whole) * 100 + Number(part.padEnd(2, "0"));
}

/** Shows an amount in a field, such as 9.50. */
export function moneyInput(cents: number) {
  return `${Math.trunc(cents / 100)}.${String(cents % 100).padStart(2, "0")}`;
}
