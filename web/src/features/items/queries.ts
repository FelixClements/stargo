import { keepPreviousData, queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { api, type Schemas, unwrap } from "@/core/client";
import type { paths } from "@/core/schema.gen";
import { useTeam } from "@/core/team/team";

export type Item = Schemas["Item"];
export type ItemFields = Schemas["ItemFields"];
export type TableQuery = Required<
  NonNullable<paths["/api/v1/teams/{teamId}/items"]["get"]["parameters"]["query"]>
>;

export const itemsQuery = (teamId: string, query: TableQuery) =>
  queryOptions({
    queryKey: ["items", teamId, query],
    queryFn: () => unwrap(api.GET("/api/v1/teams/{teamId}/items", { params: { path: { teamId }, query } })),
    placeholderData: keepPreviousData,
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

/** Creates an item, or changes it when `item` is given. */
export function useSaveItem(item?: Item) {
  const client = useQueryClient();
  const { id: teamId } = useTeam();
  return useMutation({
    mutationFn: (fields: ItemFields) =>
      item
        ? unwrap(
            api.PUT("/api/v1/teams/{teamId}/items/{id}", {
              params: { path: { teamId, id: item.id } },
              body: { ...fields, version: item.version },
            }),
          )
        : unwrap(api.POST("/api/v1/teams/{teamId}/items", { params: { path: { teamId } }, body: fields })),
    // Also after an error: with a version conflict, the list shows what changed.
    onSettled: () => client.invalidateQueries({ queryKey: ["items"] }),
  });
}

export function useDeleteItem() {
  const client = useQueryClient();
  const { id: teamId } = useTeam();
  return useMutation({
    mutationFn: (id: string) =>
      unwrap(api.DELETE("/api/v1/teams/{teamId}/items/{id}", { params: { path: { teamId, id } } })),
    onSettled: () => client.invalidateQueries({ queryKey: ["items"] }),
  });
}
