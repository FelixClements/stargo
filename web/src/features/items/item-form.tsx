import { api, unwrap } from "@/core/client";
import { Field, Form } from "@/core/form";
import { moneyInput, moneyPattern, parseMoney } from "@/core/format";
import { useTeam } from "@/core/team/team";
import type { Item } from "./queries";

/** Form for a new item, or for an existing one when `item` is given. */
export function ItemForm({ item, onClose }: { item?: Item; onClose: () => void }) {
  const { id: teamId } = useTeam();
  return (
    <Form
      button={item ? "Save" : "Add item"}
      send={(read) => {
        const fields = {
          name: read("name"),
          note: read("note"),
          quantity: Number(read("quantity")),
          unitPriceCents: parseMoney(read("price")),
          discountPercent: Number(read("discount")),
        };
        return item
          ? unwrap(api.PUT("/api/v1/teams/{teamId}/items/{id}", { params: { path: { teamId, id: item.id } }, body: { ...fields, version: item.version } }))
          : unwrap(api.POST("/api/v1/teams/{teamId}/items", { params: { path: { teamId } }, body: fields }));
      }}
      done={item ? "Item saved." : "Item added."}
      onDone={onClose}
      onCancel={onClose}
    >
      {/* When somebody else changed the item, the key puts their values in the fields. */}
      <div key={item?.version} className="space-y-4">
        <Field label="Name" name="name" defaultValue={item?.name} required maxLength={200} autoComplete="off" />
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label="Quantity" name="quantity" type="number" min={1} max={100000} defaultValue={item?.quantity ?? 1} required />
          <Field
            label="Price"
            name="price"
            inputMode="decimal"
            pattern={moneyPattern}
            title="Use an amount, such as 9.95."
            defaultValue={item && moneyInput(item.unitPriceCents)}
            required
          />
          <Field label="Discount (%)" name="discount" type="number" min={0} max={100} defaultValue={item?.discountPercent ?? 0} required />
        </div>
        <Field label="Note" name="note" rows={3} defaultValue={item?.note} maxLength={5000} />
      </div>
    </Form>
  );
}
