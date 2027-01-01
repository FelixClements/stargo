import { type SearchSchemaInput, stripSearchParams, useNavigate } from "@tanstack/react-router";
import { type ReactNode, useEffect, useRef } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Empty, Waiting } from "@/core/error-message";

const pageSize = 25; // the default of TableQuery in spec/lib/common.tsp

/** Which part of a table to show. It is in the address of the page, so a link and the back button work. */
export type TableAddress = { search: string; page: number; sort?: string; direction?: "asc" | "desc" };

/** For the route of a page with a table. `start` is what it shows first, and that is not in the address. */
export function inAddress<T extends TableAddress>(start: T, sorts: T["sort"][] = []) {
  return {
    // Somebody can type anything there.
    validateSearch: ({ search, page, sort, direction }: { [K in keyof TableAddress]?: unknown } & SearchSchemaInput): T => ({
      ...start,
      ...((typeof search === "string" || typeof search === "number") && { search: String(search).slice(0, 200) }),
      ...(Number.isInteger(page) && Number(page) >= 1 && Number(page) <= 10000 && { page: Number(page) }),
      ...(sorts.includes(sort as T["sort"]) && { sort }),
      ...(start.direction && (direction === "asc" || direction === "desc") && { direction }),
    }),
    search: { middlewares: [stripSearchParams<T>(start as never)] },
  };
}

export type Column<Row> = {
  label: string;
  show: (row: Row) => ReactNode;
  /** The name of this order in the contract, when people can sort by it. */
  sort?: string;
  /** For numbers. */
  right?: boolean;
};

type Sorting = { sort?: string; direction?: "asc" | "desc"; by: (sort: string) => void };

/** Rows with columns. On a phone, the columns are below each other. The first one is what the row is about. */
export function Rows<Row extends { id: string }>({ rows, columns, sorting }: { rows: Row[]; columns: Column<Row>[]; sorting?: Sorting }) {
  return (
    <Table>
      <TableHeader className={columns.some(({ sort }) => sort) ? "" : "max-sm:sr-only"}>
        <TableRow className="max-sm:flex max-sm:flex-wrap">
          {columns.map(({ label, sort, right }) => (
            <TableHead
              key={label}
              className={`${right ? "text-right" : ""} ${sort ? "max-sm:flex max-sm:items-center" : "max-sm:hidden"}`}
              aria-sort={sort ? (sorting?.sort === sort ? `${sorting.direction ?? "asc"}ending` : "none") : undefined}
            >
              {sort ? (
                <button type="button" className="cursor-pointer font-medium underline-offset-4 hover:underline" onClick={() => sorting?.by(sort)}>
                  {label} <span aria-hidden>{sorting?.sort !== sort ? "↕" : sorting.direction === "desc" ? "↓" : "↑"}</span>
                </button>
              ) : (
                label
              )}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((row) => (
          <TableRow key={row.id} className="max-sm:block max-sm:py-2">
            {columns.map(({ label, show, right }, index) => (
              <TableCell
                key={label}
                className={`whitespace-normal wrap-anywhere max-sm:flex max-sm:items-center max-sm:justify-between max-sm:gap-4 max-sm:py-1 ${right ? "text-right" : ""}`}
              >
                {index > 0 && <span className="text-muted-foreground sm:hidden">{label}</span>}
                <div>{show(row)}</div>
              </TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** A table with search, sorting and pages. `of` is the query, and `rows` and `count` are from its answer. */
export function DataTable<Row extends { id: string }>(props: {
  of: Parameters<typeof Waiting>[0]["on"];
  rows: Row[] | undefined;
  count: number | undefined;
  columns: Column<Row>[];
  address: TableAddress;
  /** What people can search by, such as "Search by name". */
  searchBy: string;
  /** What to say when there is nothing at all. */
  empty: string;
  /** Buttons next to the search. */
  children?: ReactNode;
}) {
  const { address, rows, count = 0 } = props;
  const navigate = useNavigate();
  const show = (change: Partial<TableAddress>, replace = false) =>
    navigate({ to: ".", search: ((before: TableAddress) => ({ ...before, page: 1, ...change })) as never, replace });
  const pages = Math.ceil(count / pageSize);
  const sortBy = (sort: string) => show({ sort, direction: address.sort === sort && address.direction === "asc" ? "desc" : "asc" });

  return (
    <>
      <div className="flex flex-wrap gap-2">
        <Search label={props.searchBy} value={address.search} onSearch={(search) => show({ search }, true)} />
        {props.children}
      </div>
      {!rows && <Waiting on={props.of} />}
      {rows?.length === 0 && <Empty>{address.search || address.page > 1 ? "Nothing found." : props.empty}</Empty>}
      {rows && rows.length > 0 && <Rows rows={rows} columns={props.columns} sorting={{ ...address, by: sortBy }} />}
      {(pages > 1 || address.page > 1) && (
        <nav aria-label="Pages" className="flex items-center gap-3 text-sm">
          <Button variant="outline" size="sm" disabled={address.page <= 1} onClick={() => show({ page: Math.min(address.page - 1, Math.max(pages, 1)) })}>
            Previous
          </Button>
          Page {address.page} of {Math.max(pages, 1)}
          <Button variant="outline" size="sm" disabled={address.page >= pages} onClick={() => show({ page: address.page + 1 })}>
            Next
          </Button>
        </nav>
      )}
    </>
  );
}

/** Searches when somebody stops typing. The back button puts an earlier text back. */
function Search({ label, value, onSearch }: { label: string; value: string; onSearch: (text: string) => void }) {
  const box = useRef<HTMLInputElement>(null);
  const searched = useRef(value);
  const timer = useRef(0);
  useEffect(() => {
    if (box.current && value !== searched.current) {
      box.current.value = value;
      searched.current = value;
    }
  }, [value]);
  // Somebody who opened another page is not searching any more.
  useEffect(() => () => window.clearTimeout(timer.current), []);
  return (
    <Input
      ref={box}
      type="search"
      aria-label="Search"
      placeholder={label}
      maxLength={200}
      className="min-w-40 flex-1"
      defaultValue={value}
      onChange={({ target }) => {
        window.clearTimeout(timer.current);
        timer.current = window.setTimeout(() => {
          searched.current = target.value;
          onSearch(target.value);
        }, 250);
      }}
    />
  );
}
