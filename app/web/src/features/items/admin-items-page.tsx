import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ErrorMessage } from "@/components/error-message";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { adminItemsQuery, type TableQuery } from "./queries";

const pageSize = 25;
const columns = [
  { sort: "name", label: "Name" },
  { sort: "owner", label: "Owner" },
  { sort: "createdAt", label: "Created" },
] as const;

export function AdminItemsPage() {
  const [query, setQuery] = useState({ sort: "createdAt", direction: "desc", page: 1, pageSize } satisfies TableQuery as Required<TableQuery>);
  const items = useQuery(adminItemsQuery(query));
  const pages = Math.max(1, Math.ceil((items.data?.total ?? 0) / pageSize));

  function sortBy(sort: Required<TableQuery>["sort"]) {
    const direction = query.sort === sort && query.direction === "asc" ? "desc" : "asc";
    setQuery({ ...query, sort, direction, page: 1 });
  }

  return (
    <>
      <h1 className="text-2xl font-semibold">All items</h1>
      <ErrorMessage error={items.error} />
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
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.data?.items.map((item) => (
            <TableRow key={item.id}>
              <TableCell>{item.name}</TableCell>
              <TableCell>{item.ownerEmail}</TableCell>
              <TableCell>{new Date(item.createdAt).toLocaleString()}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <div className="flex items-center gap-3 text-sm">
        <Button variant="outline" size="sm" disabled={query.page <= 1} onClick={() => setQuery({ ...query, page: query.page - 1 })}>
          Previous
        </Button>
        Page {query.page} of {pages}
        <Button variant="outline" size="sm" disabled={query.page >= pages} onClick={() => setQuery({ ...query, page: query.page + 1 })}>
          Next
        </Button>
      </div>
    </>
  );
}
