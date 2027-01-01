import { queryOptions } from "@tanstack/react-query";
import { api, type Schemas, unwrap } from "@/core/client";
import { keepRowsOf } from "@/core/queries";
import type { paths } from "@/core/schema.gen";

export type Item = Schemas["Item"];
type Query = Required<NonNullable<paths["/api/v1/teams/{teamId}/items"]["get"]["parameters"]["query"]>>;
/** What the address of the page tells about the table. */
export type ItemsAddress = Omit<Query, "pageSize">;

export const itemsQuery = (teamId: string, query: ItemsAddress) =>
  queryOptions({
    queryKey: ["items", teamId, query],
    queryFn: () => unwrap(api.GET("/api/v1/teams/{teamId}/items", { params: { path: { teamId }, query } })),
    placeholderData: keepRowsOf(teamId),
  });

export const itemQuery = (teamId: string, id: string) =>
  queryOptions({
    queryKey: ["items", teamId, id],
    queryFn: () => unwrap(api.GET("/api/v1/teams/{teamId}/items/{id}", { params: { path: { teamId, id } } })),
  });

export const itemFilesQuery = (teamId: string, id: string) =>
  queryOptions({
    queryKey: ["items", teamId, id, "files"],
    queryFn: () => unwrap(api.GET("/api/v1/teams/{teamId}/items/{id}/files", { params: { path: { teamId, id } } })),
  });
