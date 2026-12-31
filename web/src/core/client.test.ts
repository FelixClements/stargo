import { expect, test } from "vitest";
import { safePath } from "./client";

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
  ["/auth/login", "/"],
  ["/x/../auth/login", "/"],
])("after signing in, %j goes to %s", (next, want) => {
  expect(safePath(next)).toBe(want);
});
