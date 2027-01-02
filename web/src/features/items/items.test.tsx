import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { ItemForm } from "./item-form";
import type { Item } from "./queries";

vi.mock("@/core/team/team", () => ({ useTeam: () => ({ id: "team-1", name: "Team", role: "member" }) }));

const item: Item = {
  id: "0198c0de-0000-7000-8000-000000000001",
  name: "Old name",
  note: "",
  quantity: 2,
  unitPriceCents: 1050,
  discountPercent: 0,
  totalCents: 2100,
  mayChange: true,
  version: 3,
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function setup(status: number, answer: object) {
  const requests: Request[] = [];
  vi.stubGlobal("fetch", async (request: Request) => {
    requests.push(request.clone());
    return Response.json(answer, { status });
  });
  const onClose = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ItemForm item={item} onClose={onClose} />
    </QueryClientProvider>,
  );
  return { requests, onClose };
}

test("sends the version that the change is based on", async () => {
  const { requests, onClose } = setup(200, { ...item, name: "New name", version: 4 });
  const name = screen.getByLabelText("Name");
  await userEvent.clear(name);
  await userEvent.type(name, "New name");
  const price = screen.getByLabelText("Price");
  expect(price).toHaveProperty("value", "10.50");
  await userEvent.clear(price);
  await userEvent.type(price, "4,35");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));

  await vi.waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(requests[0]?.method).toBe("PUT");
  expect(requests[0]?.url).toContain(`/api/v1/teams/team-1/items/${item.id}`);
  expect(await requests[0]?.json()).toEqual({
    name: "New name",
    note: "",
    quantity: 2,
    unitPriceCents: 435,
    discountPercent: 0,
    version: 3,
  });
});

test("shows a version conflict and keeps the form open", async () => {
  const { onClose } = setup(409, { title: "Someone else changed this", status: 409, code: "version_conflict", requestId: "r" });
  await userEvent.click(screen.getByRole("button", { name: "Save" }));

  expect((await screen.findByRole("alert")).textContent).toContain("Someone else changed this");
  expect(onClose).not.toHaveBeenCalled();
});
