import {
  infiniteQueryOptions,
  keepPreviousData,
  queryOptions,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { api, type Schemas, unwrap } from "@/core/client";
import type { paths } from "@/core/schema.gen";

export type Item = Schemas["Item"];
export type ItemFields = Schemas["ItemFields"];
export type TableQuery = NonNullable<paths["/api/v1/admin/items"]["get"]["parameters"]["query"]>;

export const itemsQuery = infiniteQueryOptions({
  queryKey: ["items", "mine"],
  queryFn: ({ pageParam }) => unwrap(api.GET("/api/v1/items", { params: { query: { cursor: pageParam } } })),
  initialPageParam: undefined as string | undefined,
  getNextPageParam: (page) => page.nextCursor,
});

export const adminItemsQuery = (query: TableQuery) =>
  queryOptions({
    queryKey: ["items", "admin", query],
    queryFn: () => unwrap(api.GET("/api/v1/admin/items", { params: { query } })),
    placeholderData: keepPreviousData,
  });

/** Creates an item, or changes it when `item` is given. */
export function useSaveItem(item?: Item) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (fields: ItemFields) =>
      item
        ? unwrap(
            api.PUT("/api/v1/items/{id}", {
              params: { path: { id: item.id } },
              body: { ...fields, version: item.version },
            }),
          )
        : unwrap(api.POST("/api/v1/items", { body: fields })),
    // Also after an error: with a version conflict, the list shows what changed.
    onSettled: () => client.invalidateQueries({ queryKey: ["items"] }),
  });
}

export function useDeleteItem() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/api/v1/items/{id}", { params: { path: { id } } })),
    onSettled: () => client.invalidateQueries({ queryKey: ["items"] }),
  });
}
