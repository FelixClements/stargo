import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { api, unwrap } from "@/core/client";
import { ConfirmButton, Dialog } from "@/core/dialog";
import { ErrorMessage, Waiting } from "@/core/error-message";
import { Files, upload } from "@/core/files";
import { formatMoney, formatNumber } from "@/core/format";
import { History } from "@/core/history";
import { useChange } from "@/core/queries";
import { Section, Title } from "@/core/section";
import { useTeam } from "@/core/team/team";
import { ItemForm } from "./item-form";
import { itemFilesQuery, itemQuery } from "./queries";

export function ItemPage({ id }: { id: string }) {
  const { id: teamId } = useTeam();
  const path = { teamId, id };
  const item = useQuery(itemQuery(teamId, id));
  const files = useQuery(itemFilesQuery(teamId, id));
  const navigate = useNavigate();
  const [editing, setEditing] = useState(false);
  const remove = useChange(async () => {
    await unwrap(api.DELETE("/api/v1/teams/{teamId}/items/{id}", { params: { path } }));
    await navigate({ to: "/t/$teamId/items", params: { teamId } });
  }, "Item deleted.");

  if (!item.data || !files.data) {
    return <Waiting on={item.data ? files : item} />;
  }
  const { name, note, quantity, unitPriceCents, discountPercent, totalCents, mayChange } = item.data;
  return (
    <>
      <Link to="/t/$teamId/items" params={{ teamId }} className="text-muted-foreground inline-block text-sm underline underline-offset-4">
        All items
      </Link>
      <Title name={name}>
        {mayChange && (
          <>
            <Button variant="outline" onClick={() => setEditing(true)}>
              Edit
            </Button>
            <ConfirmButton
              question={`Delete “${name}”?`}
              explanation="This also deletes its files. Nobody can undo it."
              disabled={remove.isPending}
              act={() => remove.mutate()}
            >
              Delete
            </ConfirmButton>
          </>
        )}
      </Title>
      {editing && (
        <Dialog title={`Edit “${name}”`} onClose={() => setEditing(false)}>
          <ItemForm item={item.data} onClose={() => setEditing(false)} />
        </Dialog>
      )}
      <ErrorMessage error={remove.error} />
      <p className="whitespace-pre-wrap wrap-anywhere">{note}</p>
      <p>
        {formatNumber(quantity)} × {formatMoney(unitPriceCents)}
        {discountPercent > 0 && ` − ${discountPercent}%`} = <strong>{formatMoney(totalCents)}</strong>
      </p>
      <Section title="Files">
        <Files
          files={files.data.files}
          address={`/api/v1/teams/${teamId}/items/${id}/files`}
          mayChange={mayChange}
          add={(file) =>
            unwrap(api.POST("/api/v1/teams/{teamId}/items/{id}/files", { params: { path, query: { name: file.name } }, ...upload(file) }))
          }
          remove={(fileId) => unwrap(api.DELETE("/api/v1/teams/{teamId}/items/{id}/files/{fileId}", { params: { path: { ...path, fileId } } }))}
        />
      </Section>
      <Section title="History">
        <History
          of={["items", teamId, id, "history"]}
          load={(cursor) => unwrap(api.GET("/api/v1/teams/{teamId}/items/{id}/history", { params: { path, query: { cursor } } }))}
        />
      </Section>
    </>
  );
}
