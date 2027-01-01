import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act } from "react";
import { afterEach, beforeAll, expect, test, vi } from "vitest";
import { ConfirmButton } from "./dialog";
import { TypeToConfirm } from "./section";
import userEvent from "@testing-library/user-event";

afterEach(cleanup);
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = () => undefined; // the browser of the tests does not have it
  HTMLDialogElement.prototype.close = () => undefined;
});

/** Faster than React draws the page again. */
const clickTwice = (name: string) =>
  act(async () => {
    const button = screen.getByRole("button", { name, hidden: true });
    button.click();
    button.click();
  });

test("a button that asks first acts once, and once more the next time", async () => {
  const remove = vi.fn();
  render(
    <ConfirmButton question="Delete this?" aria-label="Delete the lamp" act={remove}>
      Delete
    </ConfirmButton>,
  );
  for (const times of [1, 2]) {
    await userEvent.click(screen.getByRole("button", { name: "Delete the lamp" }));
    await clickTwice("Delete");
    expect(remove).toHaveBeenCalledTimes(times);
  }
});

test("a button that needs a word acts once, and can try again", async () => {
  const remove = vi.fn(async () => {
    throw new Error("It did not work.");
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TypeToConfirm warning="This is for good." word="yes" button="Delete" act={remove} />
    </QueryClientProvider>,
  );
  await userEvent.type(screen.getByRole("textbox"), "yes");
  for (const times of [1, 2]) {
    await clickTwice("Delete");
    await screen.findByText("It did not work.");
    expect(remove).toHaveBeenCalledTimes(times);
  }
});
