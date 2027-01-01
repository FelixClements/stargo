import { useMutation, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { save } from "@/core/files";
import { formatMoney } from "@/core/money";
import { Pages } from "@/core/pages";
import { useTeam } from "@/core/team/team";
import { ItemForm } from "./item-form";
import { type Item, itemsQuery, type TableQuery, useDeleteItem } from "./queries";

const columns = [
  { sort: "name", label: "Name" },
  { sort: "author", label: "Added by" },
  { sort: "createdAt", label: "Added" },
] as const;

export function ItemsPage() {
  const team = useTeam();
  const [query, setQuery] = useState<TableQuery>({ sort: "createdAt", direction: "desc", page: 1, pageSize: 25, search: "" });
  const items = useQuery(itemsQuery(team.id, query));

  const { page: _page, pageSize: _pageSize, ...shown } = query;
  const toExcel = useMutation({
    mutationFn: () => unwrap(api.GET("/api/v1/teams/{teamId}/items/export", { params: { path: { teamId: team.id }, query: shown }, parseAs: "blob" })),
    onSuccess: (file) => save(file, "Items.xlsx"),
  });

  function sortBy(sort: TableQuery["sort"]) {
    const direction = query.sort === sort && query.direction === "asc" ? "desc" : "asc";
    setQuery({ ...query, sort, direction, page: 1 });
  }

  return (
    <>
      <h1 className="text-2xl font-semibold">Items</h1>
      <Card>
        <CardHeader>
          <CardTitle>New item</CardTitle>
        </CardHeader>
        <CardContent>
          <ItemForm />
        </CardContent>
      </Card>
      <div className="flex gap-2">
        <Input
          type="search"
          aria-label="Search"
          placeholder="Search by name"
          maxLength={200}
          value={query.search}
          onChange={(event) => setQuery({ ...query, search: event.target.value, page: 1 })}
        />
        <Button variant="outline" disabled={toExcel.isPending} onClick={() => toExcel.mutate()}>
          Save as Excel
        </Button>
      </div>
      <ErrorMessage error={items.error ?? toExcel.error} />
      {items.isPending && <p>Loading…</p>}
      {items.data?.count === 0 && (
        <p className="text-muted-foreground">{query.search ? "Nothing found." : "There are no items yet."}</p>
      )}
      {items.data && items.data.count > 0 && (
        <Table>
          <TableHeader>
            <TableRow>
              {columns.map(({ sort, label }) => (
                <TableHead key={sort} aria-sort={query.sort === sort ? `${query.direction}ending` : "none"}>
                  <button type="button" className="cursor-pointer font-medium" onClick={() => sortBy(sort)}>
                    {label} {query.sort === sort && (query.direction === "asc" ? "↑" : "↓")}
                  </button>
                </TableHead>
              ))}
              <TableHead className="text-right">Total</TableHead>
              <TableHead>
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.data.items.map((item) => (
              <ItemRow key={item.id} item={item} />
            ))}
          </TableBody>
        </Table>
      )}
      <Pages count={items.data?.count ?? 0} query={query} show={(page) => setQuery({ ...query, page })} />
    </>
  );
}

function ItemRow({ item }: { item: Item }) {
  const team = useTeam();
  const [editing, setEditing] = useState(false);
  const remove = useDeleteItem();

  if (editing) {
    return (
      <TableRow>
        <TableCell colSpan={5} className="whitespace-normal">
          {/* The key loads the newest values into the form after a version conflict. */}
          <ItemForm key={item.version} item={item} onDone={() => setEditing(false)} />
        </TableCell>
      </TableRow>
    );
  }
  return (
    <TableRow>
      <TableCell className="min-w-40 whitespace-normal wrap-anywhere">
        <Link to="/t/$teamId/items/$itemId" params={{ teamId: team.id, itemId: item.id }} className="font-medium underline underline-offset-4">
          {item.name}
        </Link>
        <p className="text-muted-foreground whitespace-pre-wrap">{item.note}</p>
        <ErrorMessage error={remove.error} />
      </TableCell>
      <TableCell>{item.authorName ?? "Former member"}</TableCell>
      <TableCell>{new Date(item.createdAt).toLocaleDateString()}</TableCell>
      <TableCell className="text-right">{formatMoney(item.totalCents)}</TableCell>
      <TableCell className="space-x-2 text-right">
        {item.mayChange && (
          <>
            <Button variant="outline" size="sm" aria-label={`Edit ${item.name}`} onClick={() => setEditing(true)}>
              Edit
            </Button>
            <Button
              variant="outline"
              size="sm"
              aria-label={`Delete ${item.name}`}
              disabled={remove.isPending}
              onClick={() => window.confirm(`Delete "${item.name}"?`) && remove.mutate(item.id)}
            >
              Delete
            </Button>
          </>
        )}
      </TableCell>
    </TableRow>
  );
}
