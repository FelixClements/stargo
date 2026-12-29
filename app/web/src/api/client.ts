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

/** Returns the data of an API call, or throws an ApiError. */
export async function unwrap<T>(call: Promise<{ data?: T; error?: Schemas["Problem"] }>): Promise<T> {
  const { data, error } = await call;
  if (error) {
    throw new ApiError(error);
  }
  return data as T;
}

/** Goes to the sign-in page, and comes back to the current page afterwards. */
export function signIn() {
  const here = window.location.pathname + window.location.search;
  window.location.assign(`/auth/login?next=${encodeURIComponent(here)}`);
}

export async function signOut() {
  const response = await fetch("/auth/logout", { method: "POST" });
  if (!response.ok) {
    throw new Error("Signing out failed. Try again.");
  }
}
