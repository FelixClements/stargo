import { afterEach, expect, test, vi } from "vitest";
import { ApiError, api, invitationToken, linkToken, safePath, takeSecret, unwrap } from "./client";

afterEach(() => void vi.unstubAllGlobals());

test.each([
  ["/", "/"],
  ["/t/1/items?a=b", "/t/1/items?a=b"],
  ["/invitation", "/invitation"],
  ["", "/"],
  ["items", "/"],
  ["https://evil.example", "/"],
  ["//evil.example", "/"],
  ["/\\evil.example", "/"],
  ["/\t/evil.example", "/"],
  ["javascript:alert(1)", "/"],
  ["/.//evil.example", "/"],
  ["/x/..//evil.example", "/"],
  ["/auth/login", "/"],
  ["/x/../auth/login", "/"],
  ["/auth", "/"],
  ["/auth?a=b", "/"],
  ["/authors", "/authors"],
  ["/caf%C3%A9", "/caf%C3%A9"],
  ["/%61uth/login", "/"],
  ["/auth%2Flogin", "/"],
  ["/x%2F..%2Fauth/login", "/"],
  ["/%2Fevil.example", "/"],
  ["/%5Cevil.example", "/"],
  ["/%09/evil.example", "/"],
  ["/%", "/"],
  [`/${"a".repeat(2047)}`, `/${"a".repeat(2047)}`],
  [`/${"a".repeat(2048)}`, "/"],
])("after signing in, %j goes to %s", (next, want) => {
  expect(safePath(next)).toBe(want);
});

test.each([
  ["/link", linkToken],
  ["/invitation", invitationToken],
])("the secret of %s leaves the address", (page, token) => {
  window.history.pushState(null, "", `${page}#secret-of-${page}`);
  takeSecret();
  expect(window.location.href).toBe(`${window.location.origin}${page}`);
  expect(token()).toBe(`secret-of-${page}`);
});

// Caddy and other proxies answer like this while the app starts again.
test.each([
  ["nothing at all", new Response(null, { status: 502, headers: { "Content-Length": "0" } }), "not available now (502)"],
  ["a page", new Response("<html>Bad gateway</html>", { status: 503 }), "not available now (503)"],
  ["JSON of something else", new Response('{"message":"no"}', { status: 500 }), "not available now (500)"],
  ["a page that looks fine", new Response("<html>Wait</html>", { status: 200 }), "does not answer"],
  ["no connection", new TypeError("Failed to fetch"), "does not answer"],
  ["a Problem", new Response('{"title":"This is too long.","status":400,"code":"x"}', { status: 400 }), "This is too long."],
])("an answer with %s is an error that says what to do", async (_, answer, want) => {
  vi.stubGlobal("fetch", async () => {
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
  const error = await unwrap(api.PUT("/api/v1/account/name", { body: { name: "x" } })).catch((reason: unknown) => reason);
  expect(String(error)).toContain(want);
  expect(error instanceof ApiError).toBe(want.startsWith("This"));
});
