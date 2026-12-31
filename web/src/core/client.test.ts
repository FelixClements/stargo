import { expect, test } from "vitest";
import { invitationToken, linkToken, safePath, takeSecret } from "./client";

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
