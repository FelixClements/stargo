import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { Field, Form } from "./form";

afterEach(cleanup);

function setup() {
  const send = vi.fn(() => new Promise((done) => setTimeout(done, 20)));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Form button="Save" send={send}>
        <Field label="Name" name="name" hint="Any name." required />
        <Field label="Number" name="number" type="number" min={1} max={100000} defaultValue={0} />
        <Field label="Price" name="price" pattern="\d+" title="Use an amount." defaultValue="x" />
      </Form>
    </QueryClientProvider>,
  );
  return send;
}

test("sends a form once, also after two fast clicks", async () => {
  const send = setup();
  await userEvent.type(screen.getByLabelText("Name"), "Bicycle");
  for (const [label, value] of [["Number", "3"], ["Price", "9"]] as const) {
    fireEvent.input(screen.getByLabelText(label), { target: { value } });
  }
  const form = screen.getByRole("button").closest("form") as HTMLFormElement;
  fireEvent.submit(form);
  fireEvent.submit(form);
  await vi.waitFor(() => expect(screen.getByLabelText("Name")).toHaveProperty("value", ""));
  expect(send).toHaveBeenCalledOnce();
  // What was filled in before, such as the name of a team, does not go back to how it was.
  expect(screen.getByLabelText("Number")).toHaveProperty("value", "3");
});

test("tells next to each field what is wrong, until it is right", async () => {
  const send = setup();
  await userEvent.click(screen.getByRole("button"));
  for (const text of ["Fill this in.", "Use 1 or more.", "Use an amount."]) {
    screen.getByText(text);
  }
  const name = screen.getByLabelText("Name");
  expect(document.activeElement).toBe(name);
  const ids = name.getAttribute("aria-describedby")?.split(" ") ?? [];
  expect(ids.map((id) => document.getElementById(id)?.textContent)).toEqual(["Fill this in.", "Any name."]);

  await userEvent.type(name, "B");
  expect(screen.queryByText("Fill this in.")).toBeNull();
  fireEvent.input(screen.getByLabelText("Number"), { target: { value: "100001" } });
  screen.getByText("Use 100,000 or less.");
  expect(send).not.toHaveBeenCalled();
});
