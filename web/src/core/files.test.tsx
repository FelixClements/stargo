import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { Files, sizeOf, upload } from "./files";

afterEach(cleanup);

test("sends the content of a file, but not when it is too large", async () => {
  const add = vi.fn(async (_file: File) => undefined);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Files files={[]} address="/files" mayChange add={add} remove={async () => undefined} />
    </QueryClientProvider>,
  );
  const large = new File(["x"], "large.pdf");
  Object.defineProperty(large, "size", { value: 25 * 1024 * 1024 + 1 });
  await userEvent.upload(screen.getByLabelText("Add a file"), large);
  expect((await screen.findByRole("alert")).textContent).toContain("too large");
  expect(add).not.toHaveBeenCalled();

  const file = new File(["text"], "a.txt", { type: "text/html" });
  await userEvent.upload(screen.getByLabelText("Add a file"), file);
  await vi.waitFor(() => expect(add).toHaveBeenCalled());
  expect(upload(file).bodySerializer()).toBe(file);
  expect(upload(file).headers["Content-Type"]).toBe("application/octet-stream");
});

test("shows the size of a file", () => {
  expect([1, 1024, 340 * 1024, 2.5 * 1024 * 1024].map(sizeOf)).toEqual(["1 KB", "1 KB", "340 KB", "2.5 MB"]);
});
