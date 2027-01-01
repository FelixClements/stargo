import { type ComponentProps, type FormEvent, type ReactNode, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ErrorMessage } from "@/core/error-message";
import { formatNumber } from "@/core/format";
import { useChange } from "@/core/queries";

/** Returns what is in the field with this name. */
export type Read = (name: string) => string;

/**
 * A form with its button. It shows what went wrong, and cannot be sent twice. Afterwards it shows `done` as a short message.
 *
 *     <Form button="Save" send={(read) => unwrap(api.PUT(…, { body: { name: read("name") } }))} done="Saved.">
 *       <Field label="Name" name="name" required />
 *     </Form>
 */
export function Form(props: {
  button: string;
  send: (read: Read) => Promise<unknown>;
  done?: string;
  onDone?: () => void;
  onCancel?: () => void;
  look?: ComponentProps<typeof Button>["variant"];
  children: ReactNode;
}) {
  const sending = useRef(false);
  const change = useChange(props.send, props.done);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    // The button turns off only when React draws the page again. Two fast clicks are faster.
    if (sending.current) {
      return;
    }
    sending.current = true;
    const form = event.currentTarget;
    const data = new FormData(form);
    change.mutate((name) => String(data.get(name) ?? ""), {
      onSuccess: () => {
        // Empty again for the next one. But a name that somebody changed stays as it is now.
        for (const box of form.querySelectorAll<Box>("input, textarea")) {
          if (box.defaultValue) {
            box.defaultValue = box.value;
          }
        }
        form.reset();
        props.onDone?.();
      },
      onSettled: () => {
        sending.current = false;
      },
    });
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      {props.children}
      <ErrorMessage error={change.error} />
      <div className="flex gap-2">
        <Button type="submit" variant={props.look} disabled={change.isPending}>
          {props.button}
        </Button>
        {props.onCancel && (
          <Button variant="outline" type="button" onClick={props.onCancel}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  );
}

type Box = HTMLInputElement | HTMLTextAreaElement;

/** A box to type in, with its label and what is wrong with it. `hint` explains what to fill in. With `rows`, it has room for more text. */
export function Field({ label, hint, ...box }: { label: string; hint?: string; rows?: number } & Omit<ComponentProps<"input">, "ref">) {
  const id = useId();
  const [problem, setProblem] = useState("");
  const all = {
    ...box,
    id,
    "aria-invalid": problem !== "",
    "aria-describedby": [problem && `${id}-problem`, hint && `${id}-hint`].filter(Boolean).join(" ") || undefined,
    // The browser checks the form. This shows its findings next to each field, in the language of the app.
    onInvalid: (event: FormEvent<Box>) => {
      event.preventDefault();
      setProblem(problemOf(event.currentTarget));
      if (event.currentTarget.form?.querySelector(":invalid") === event.currentTarget) {
        event.currentTarget.focus();
      }
    },
    onInput: (event: FormEvent<Box>) => problem && setProblem(problemOf(event.currentTarget)),
  };
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      {box.rows ? <Textarea {...(all as ComponentProps<"textarea">)} /> : <Input {...all} />}
      {problem && (
        <p id={`${id}-problem`} className="text-destructive text-sm">
          {problem}
        </p>
      )}
      {hint && (
        <p id={`${id}-hint`} className="text-muted-foreground text-sm">
          {hint}
        </p>
      )}
    </div>
  );
}

function problemOf(box: Box) {
  const { validity: is, title, minLength } = box;
  const { min = "", max = "" } = box instanceof HTMLInputElement ? box : {};
  switch (true) {
    case is.valid:
      return "";
    case is.valueMissing && !is.badInput:
      return "Fill this in.";
    case is.tooShort:
      return `Use at least ${minLength} characters.`;
    case is.rangeUnderflow:
      return `Use ${formatNumber(Number(min))} or more.`;
    case is.rangeOverflow:
      return `Use ${formatNumber(Number(max))} or less.`;
    case is.badInput || is.stepMismatch:
      return "Use a whole number.";
    case is.typeMismatch:
      return "This is not an email address.";
    default:
      return title;
  }
}
