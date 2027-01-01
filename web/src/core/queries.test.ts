import { afterEach, expect, test, vi } from "vitest";
import { keepRowsOf, meQuery, queryClient } from "./queries";

afterEach(() => void vi.unstubAllGlobals());

test("a page never gets the name of somebody else who signed in", async () => {
  const signedIn = (id: string) => vi.stubGlobal("fetch", async () => Response.json({ id, timeZone: "UTC" }));
  const me = () => queryClient.fetchQuery({ ...meQuery, staleTime: 0 });
  signedIn("a");
  expect(await me()).toHaveProperty("id", "a");
  signedIn("b");
  const waited = new Promise((done) => setTimeout(done, 50, "nothing yet"));
  expect(await Promise.race([me(), waited])).toBe("nothing yet");
});

test("a table keeps its rows while the next come, but not those of another team", () => {
  const of = (team: string) => ({ queryKey: ["items", team, { page: 1 }] });
  expect(keepRowsOf("a")(["row"], of("a"))).toEqual(["row"]);
  expect(keepRowsOf("a")(["row"], of("b"))).toBeUndefined();
});
