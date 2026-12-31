import { type ComponentProps, type FormEvent, useId } from "react";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

/** An input with its label. `hint` explains what to fill in. */
export function Field({ label, hint, ...input }: { label: string; hint?: string } & ComponentProps<typeof Input>) {
  const id = useId();
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      <Input id={id} aria-describedby={hint && `${id}-hint`} {...input} />
      {hint && (
        <p id={`${id}-hint`} className="text-muted-foreground text-sm">
          {hint}
        </p>
      )}
    </div>
  );
}

/** Handles a form without loading the page again. `read` returns what is in a field. */
export function onSubmit(handle: (read: (name: string) => string, form: HTMLFormElement) => void) {
  return (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    handle((name) => String(data.get(name) ?? ""), event.currentTarget);
  };
}
