import { type FormEvent, useId } from "react";
import { ErrorMessage } from "@/components/error-message";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { type Item, useSaveItem } from "./queries";

/** Form for a new item, or for an existing one when `item` is given. */
export function ItemForm({ item, onDone }: { item?: Item; onDone?: () => void }) {
  const id = useId();
  const save = useSaveItem(item);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    save.mutate(
      { name: String(data.get("name")), note: String(data.get("note")) },
      {
        onSuccess: () => {
          form.reset();
          onDone?.();
        },
      },
    );
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor={`${id}-name`}>Name</Label>
        <Input id={`${id}-name`} name="name" defaultValue={item?.name} required maxLength={200} autoComplete="off" />
      </div>
      <div className="space-y-2">
        <Label htmlFor={`${id}-note`}>Note</Label>
        <Textarea id={`${id}-note`} name="note" defaultValue={item?.note} maxLength={5000} />
      </div>
      <ErrorMessage error={save.error} />
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending}>
          {item ? "Save" : "Add item"}
        </Button>
        {onDone && (
          <Button type="button" variant="outline" onClick={onDone}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  );
}
