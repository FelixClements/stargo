import { ApiError, api } from "./client";

// What browsers write about a mistake in the code. Any other text can have something in it that
// somebody typed, so then only the kind of error and the place in the code go to the server.
const ofBrowser = [
  /^Cannot (?:read|set) properties of (?:undefined|null) \((?:reading|setting) '[\w$]+'\)$/,
  /^can't access property "[\w$]+", [\w$.]+ is (?:undefined|null)$/,
  /^(?:undefined|null) is not an object \(evaluating '[\w$.]+'\)$/,
  /^[\w$.]+ is not (?:a function|a constructor|defined|iterable)$/,
  /^Minified React error #\d+/,
  /^Failed to fetch(?: dynamically imported module)?|^Load failed$|^NetworkError when attempting to fetch resource|^Maximum call stack size exceeded$|^too much recursion$/,
];

/** What the log gets about an error, or nothing for an answer of the server, which is there already. */
export function describe(error: unknown) {
  if (error instanceof ApiError) {
    return undefined;
  }
  if (!(error instanceof Error)) {
    return { name: "Unknown", message: "", stack: "" };
  }
  const message = ofBrowser.map((pattern) => pattern.exec(error.message)?.[0]).find(Boolean) ?? "";
  // Chrome writes "at save (https://…/index.js:1:234)", and Firefox and Safari "save@https://…/index.js:1:234".
  const places = (error.stack ?? "").matchAll(/([\w$.]*)(?: \(|@| )https?:\/\/[^/\s]+([\w$./-]+:\d+:\d+)/g);
  const stack = Array.from(places, ([, name, place]) => (name && name !== "at" ? `${name} ${place}` : place)).slice(0, 10);
  return { name: /^[A-Za-z]{1,50}$/.test(error.name) ? error.name : "Error", message: message.slice(0, 200), stack: stack.join("\n") };
}

const sent = new Set<string>();
let currentPage = () => "";

/** Sends a mistake in a page to the log of the server. One page sends each mistake once, and at most five. */
export function report(error: unknown) {
  const found = describe(error);
  const key = JSON.stringify(found);
  if (!found || sent.has(key) || sent.size === 5) {
    return;
  }
  sent.add(key);
  // Without the server there is nobody to tell.
  api.POST("/api/v1/browser-errors", { body: { ...found, page: currentPage() } }).catch(() => undefined);
}

/** Runs once. `page` is the name of the current page in the code, so without IDs. */
export function watchErrors(page: () => string) {
  currentPage = page;
  window.addEventListener("error", (event) => report(event.error));
  window.addEventListener("unhandledrejection", (event) => report(event.reason));
}
