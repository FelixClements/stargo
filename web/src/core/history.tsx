import { useInfiniteQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import type { Schemas } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { formatMoney } from "@/core/money";

/** What people changed, newest first. `of` is the key of the query: begin with the key of the records themselves. */
export function History({ of, load }: { of: string[]; load: (cursor?: string) => Promise<Schemas["HistoryPage"]> }) {
  const history = useInfiniteQuery({
    queryKey: of,
    queryFn: ({ pageParam }) => load(pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.nextCursor,
  });
  const entries = history.data?.pages.flatMap((page) => page.entries) ?? [];
  return (
    <div className="space-y-4">
      <ErrorMessage error={history.error} />
      {history.isPending && <p>Loading…</p>}
      {history.isSuccess && entries.length === 0 && <p className="text-muted-foreground">Nothing happened yet.</p>}
      <ul aria-label="History" className="divide-y text-sm">
        {entries.map((entry) => (
          <li key={entry.id} className="space-y-1 py-3 wrap-anywhere">
            <p>
              <span className="font-medium">{entry.personName ?? (entry.byApp ? "The app" : "Former member")}</span> {entry.action}{" "}
              {words(entry.table)} {entry.recordName && `“${entry.recordName}”`}
              <span className="text-muted-foreground"> · {new Date(entry.createdAt).toLocaleString()}</span>
            </p>
            <ul className="text-muted-foreground">
              {entry.changes.map((change) => (
                <li key={change.field}>{describe(entry.action, change)}</li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
      {history.hasNextPage && (
        <Button variant="outline" onClick={() => history.fetchNextPage()} disabled={history.isFetchingNextPage}>
          Show more
        </Button>
      )}
    </div>
  );
}

function describe(action: string, { field, before, after, hidden }: Schemas["HistoryChange"]) {
  const name = words(field.replace(/_(cents|percent|at|id)$/, ""));
  const label = name.charAt(0).toUpperCase() + name.slice(1);
  if (hidden || field.endsWith("_id")) {
    return `${label} changed`;
  }
  if (action === "changed") {
    return `${label}: ${show(field, before)} → ${show(field, after)}`;
  }
  return `${label}: ${show(field, action === "created" ? after : before)}`;
}

const words = (name: string) => name.replaceAll("_", " ");

/** The name of a column tells what is in it: `price_cents`, `discount_percent`, `paid_at`. */
export function show(field: string, value: unknown): string {
  if (value === null || value === undefined || value === "") {
    return "nothing";
  }
  if (typeof value === "number" && field.endsWith("_cents")) {
    return formatMoney(value);
  }
  if (typeof value === "number" && field.endsWith("_percent")) {
    return `${value}%`;
  }
  if (typeof value === "string" && field.endsWith("_at")) {
    return new Date(value).toLocaleString();
  }
  if (typeof value === "boolean") {
    return value ? "yes" : "no";
  }
  return typeof value === "string" ? value : JSON.stringify(value);
}
