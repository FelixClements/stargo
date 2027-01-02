import createClient from "openapi-fetch";
import type { components, paths } from "./schema.gen";

// The only way to call the server. Addresses, parameters and answers are typed
// by the API contract: a mistake is a TypeScript error.
export const api = createClient<paths>({
  baseUrl: window.location.origin,
  // Looks fetch up at each call, so that tests can replace it.
  fetch: (request) => fetch(request),
});

export type Schemas = components["schemas"];

/** An answer from the server that is not a success. */
export class ApiError extends Error {
  readonly problem: Schemas["Problem"];

  constructor(problem: Schemas["Problem"]) {
    super(problem.detail ? `${problem.title}: ${problem.detail}` : problem.title);
    this.problem = problem;
  }
}

/**
 * Returns the data of an API call, or throws an ApiError. When the app is away for a moment, there is no
 * answer, or one of what stands in front of it. Then the error is another one, and trying again helps.
 */
export async function unwrap<T>(call: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  const { data, error, response } = await call.catch(() => {
    throw new Error("The app does not answer. Try again in a moment.");
  });
  if (isProblem(error)) {
    throw new ApiError(error);
  }
  if (!response.ok) {
    throw new Error(`The app is not available now (${response.status}). Try again in a moment.`);
  }
  return data as T;
}

const isProblem = (error: unknown): error is Schemas["Problem"] => typeof error === "object" && error !== null && "title" in error && "status" in error;

/** Goes to the sign-in page, and comes back to the current page afterwards. */
export function signIn() {
  const here = window.location.pathname + window.location.search;
  window.location.assign(`/sign-in?next=${encodeURIComponent(here)}`);
}

/** Goes to the sign-in service, which is outside this app. */
export function signInElsewhere(next: string) {
  window.location.assign(`/auth/login?next=${encodeURIComponent(next)}`);
}

export async function signOut() {
  const response = await fetch("/auth/logout", { method: "POST" });
  if (!response.ok) {
    throw new Error("Signing out failed. Try again.");
  }
}

/** Returns `next` when it is a page of this app, and the start page otherwise. A link can have any text there. */
export function safePath(next: string): string {
  const url = URL.canParse(next, window.location.origin) ? new URL(next, window.location.origin) : undefined;
  if (next.length > 2048 || !next.startsWith("/") || url?.origin !== window.location.origin || !isPage(url.pathname)) {
    return "/";
  }
  return url.pathname + url.search;
}

/** "/.//other.example" is a page of this app, but its path "//other.example" is another website. It can also be in codes: "/%2F". */
function isPage(path: string): boolean {
  try {
    return !/\/\/|\\|\p{Cc}|\/\.\.?(\/|$)|^\/auth(\/|$)/u.test(decodeURIComponent(path));
  } catch {
    return false;
  }
}

// The secret of a link in an email is after the # of its address. Browsers do not send that part to
// a server, but they do show it and remember it. So the app takes it out before it shows anything.

const pages = ["/link", "/invitation", "/new-address"];
const invitation = "invitation";

let secret = "";

/** Runs once, when the app starts. A browser does not load the page again for another # by itself. */
export function takeSecret() {
  const { pathname, search, hash } = window.location;
  if (hash && pages.includes(pathname)) {
    secret = hash.slice(1);
    window.history.replaceState(null, "", pathname + search);
    if (pathname === "/invitation") {
      // This tab remembers it, because somebody may have to sign in first.
      sessionStorage.setItem(invitation, secret);
    }
  }
  window.addEventListener("hashchange", () => window.location.hash && pages.includes(window.location.pathname) && window.location.reload());
}

/** The secret of the link, or an empty text when the page was loaded again. */
export const linkToken = () => secret;

export const invitationToken = () => sessionStorage.getItem(invitation) ?? "";

export const forgetInvitation = () => sessionStorage.removeItem(invitation);

// Whether this browser shows the app light or dark. It is not about the account, so the browser keeps it.

const appearances = ["system", "light", "dark"] as const;
export type Appearance = (typeof appearances)[number];

export function appearance(): Appearance {
  const chosen = localStorage.getItem("appearance");
  return appearances.find((one) => one === chosen) ?? "system";
}

export function setAppearance(chosen: Appearance) {
  localStorage.setItem("appearance", chosen);
  document.documentElement.dataset.appearance = chosen;
}
