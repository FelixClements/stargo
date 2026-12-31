import { useId } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { moneyInput, moneyPattern, parseMoney } from "@/core/money";
import { type Item, useSaveItem } from "./queries";

/** Form for a new item, or for an existing one when `item` is given. */
export function ItemForm({ item, onDone }: { item?: Item; onDone?: () => void }) {
  const id = useId();
  const save = useSaveItem(item);

  const submit = onSubmit((read, form) => {
    save.mutate(
      {
        name: read("name"),
        note: read("note"),
        quantity: Number(read("quantity")),
        unitPriceCents: parseMoney(read("price")),
        discountPercent: Number(read("discount")),
      },
      {
        onSuccess: () => {
          form.reset();
          onDone?.();
        },
      },
    );
  });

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
