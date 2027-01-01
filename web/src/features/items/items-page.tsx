import { useMutation, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { api, unwrap } from "@/core/client";
import { Dialog } from "@/core/dialog";
import { ErrorMessage } from "@/core/error-message";
import { save } from "@/core/files";
import { formatDate, formatMoney } from "@/core/format";
import { Title } from "@/core/section";
import { DataTable } from "@/core/table";
import { useTeam } from "@/core/team/team";
import { ItemForm } from "./item-form";
import { type ItemsAddress, itemsQuery } from "./queries";

export function ItemsPage({ address }: { address: ItemsAddress }) {
  const { id: teamId } = useTeam();
  const [adding, setAdding] = useState(false);
  const items = useQuery(itemsQuery(teamId, address));
  const toExcel = useMutation({
    mutationFn: () => {
      const { page: _page, ...query } = address;
      return unwrap(api.GET("/api/v1/teams/{teamId}/items/export", { params: { path: { teamId }, query }, parseAs: "blob" }));
    },
    onSuccess: (file) => save(file, "Items.xlsx"),
  });

  return (
    <>
      <Title name="Items">
        <Button onClick={() => setAdding(true)}>New item</Button>
      </Title>
      {adding && (
        <Dialog title="New item" onClose={() => setAdding(false)}>
          <ItemForm onClose={() => setAdding(false)} />
        </Dialog>
      )}
      <ErrorMessage error={toExcel.error} />
      <DataTable
        of={items}
        rows={items.data?.items}
        count={items.data?.count}
        address={address}
        searchBy="Search by name"
        empty="There are no items yet."
        columns={[
          {
            label: "Name",
            sort: "name",
            show: ({ id, name }) => (
              <Link to="/t/$teamId/items/$itemId" params={{ teamId, itemId: id }} className="font-medium underline underline-offset-4">
                {name}
              </Link>
            ),
          },
          { label: "Added by", sort: "author", show: ({ authorName }) => authorName ?? "Former member" },
          { label: "Added", sort: "createdAt", show: ({ createdAt }) => formatDate(createdAt) },
          { label: "Total", right: true, show: ({ totalCents }) => formatMoney(totalCents) },
        ]}
      >
        <Button variant="outline" disabled={toExcel.isPending} onClick={() => toExcel.mutate()}>
          Save as Excel
        </Button>
      </DataTable>
    </>
  );
}
