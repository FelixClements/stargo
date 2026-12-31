import { type FormEvent, type ComponentProps, useId } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ErrorMessage } from "@/core/error-message";
import { moneyInput, moneyPattern, parseMoney } from "@/core/money";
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
      {
        name: String(data.get("name")),
        note: String(data.get("note")),
        quantity: Number(data.get("quantity")),
        unitPriceCents: parseMoney(String(data.get("price"))),
        discountPercent: Number(data.get("discount")),
      },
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
      <Field label="Name" name="name" defaultValue={item?.name} required maxLength={200} autoComplete="off" />
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label="Quantity" name="quantity" type="number" min={1} max={100000} defaultValue={item?.quantity ?? 1} required />
        <Field
          label="Price"
          name="price"
          inputMode="decimal"
          pattern={moneyPattern}
          title="An amount, such as 9.95"
          defaultValue={item && moneyInput(item.unitPriceCents)}
          required
        />
        <Field label="Discount (%)" name="discount" type="number" min={0} max={100} defaultValue={item?.discountPercent ?? 0} required />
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

function Field({ label, ...input }: { label: string } & ComponentProps<typeof Input>) {
  const id = useId();
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      <Input id={id} {...input} />
    </div>
  );
}
