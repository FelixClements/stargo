import { afterEach, expect, test, vi } from "vitest";
import { describe, report, watchErrors } from "./browser-errors";
import { ApiError } from "./client";

afterEach(() => vi.unstubAllGlobals());

const error = (message: string, stack = "") => Object.assign(new TypeError(message), { stack });

test("tells where in the code, in each browser", () => {
  const chrome = `TypeError: x
    at save (https://app.example.com/assets/index-a1.js:1:234)
    at https://app.example.com/assets/index-a1.js:1:99?token=secret
    at async Promise.all (index 0)`;
  expect(describe(error("x.y is not a function", chrome))).toEqual({
    name: "TypeError",
    message: "x.y is not a function",
    stack: "save /assets/index-a1.js:1:234\n/assets/index-a1.js:1:99",
  });
  const firefox = "save@https://app.example.com/assets/index-a1.js:1:234\n@https://app.example.com/assets/index-a1.js:1:99";
  expect(describe(error('can\'t access property "name", e is undefined', firefox))).toEqual({
    name: "TypeError",
    message: 'can\'t access property "name", e is undefined',
    stack: "save /assets/index-a1.js:1:234\n/assets/index-a1.js:1:99",
  });
});

test("sends nothing that somebody typed or saw", () => {
  for (const text of [
    "Cannot use 'in' operator to search for 'a' in my medical file",
    "Unexpected token 'm', \"my medical file\" is not valid JSON",
    "Cannot create property 'a' on string 'my medical file'",
    "my medical file is not a function",
  ]) {
    expect(JSON.stringify(describe(error(text, `TypeError: ${text}\n    at save (https://a.example/index.js:1:2)`)))).not.toContain("medical");
  }
  expect(describe("my medical file")).toEqual({ name: "Unknown", message: "", stack: "" });
});

test("sends each mistake once, and not what the server answered", async () => {
  const fetch = vi.fn<(request: Request) => Promise<Response>>(async () => new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetch);
  watchErrors(() => "/t/$teamId/items/$itemId");
  report(new ApiError({ title: "Not found", status: 404, code: "not_found", requestId: "1" }));
  for (let n = 0; n < 3; n++) {
    window.dispatchEvent(new ErrorEvent("error", { error: error("e is not defined") }));
  }
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(await fetch.mock.calls[0]?.[0].json()).toEqual({ name: "TypeError", message: "e is not defined", stack: "", page: "/t/$teamId/items/$itemId" });
  for (let n = 0; n < 20; n++) {
    report(error(`e${n} is not defined`));
  }
  expect(fetch).toHaveBeenCalledTimes(5);
});
