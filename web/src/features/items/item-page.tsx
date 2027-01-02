import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Files, upload } from "@/core/files";
import { History } from "@/core/history";
import { formatMoney } from "@/core/money";
import { Section } from "@/core/section";
import { useTeam } from "@/core/team/team";
import { itemFilesQuery, itemQuery } from "./queries";

export function ItemPage({ id }: { id: string }) {
  const { id: teamId } = useTeam();
  const item = useQuery(itemQuery(teamId, id));
  const files = useQuery(itemFilesQuery(teamId, id));
  const path = { teamId, id };

  if (!item.data || !files.data) {
    return item.error || files.error ? <ErrorMessage error={item.error ?? files.error} /> : <p>Loading…</p>;
  }
  const { name, note, quantity, unitPriceCents, discountPercent, totalCents, mayChange } = item.data;
  return (
    <>
      <Link to="/t/$teamId/items" params={{ teamId }} className="text-muted-foreground text-sm underline underline-offset-4">
        All items
      </Link>
      <h1 className="text-2xl font-semibold wrap-anywhere">{name}</h1>
      <p className="whitespace-pre-wrap wrap-anywhere">{note}</p>
      <p>
        {quantity} × {formatMoney(unitPriceCents)}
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
