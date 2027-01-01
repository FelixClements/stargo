import { expect, test } from "vitest";
import { inAddress } from "./table";

const start = { search: "", page: 1, sort: "added", direction: "desc" } as const;
const { validateSearch } = inAddress<{ search: string; page: number; sort: "added" | "name"; direction: "asc" | "desc" }>(start, ["added", "name"]);

test.each([
  [{}, start],
  [{ search: 2026, page: 3, sort: "name", direction: "asc" }, { search: "2026", page: 3, sort: "name", direction: "asc" }],
  [{ search: ["a"], page: -1, sort: "password", direction: "up" }, start],
  [{ page: 1.5 }, start],
  [{ page: "2" }, start],
])("reads %j from an address", (address, result) => {
  expect(validateSearch(address as never)).toEqual(result);
});

test("a table without sorting never asks the server for it", () => {
  expect(inAddress({ search: "", page: 1 }).validateSearch({ sort: "name", direction: "asc" } as never)).toEqual({ search: "", page: 1 });
});
