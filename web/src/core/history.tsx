import { useInfiniteQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import type { Schemas } from "@/core/client";
import { Empty, Waiting } from "@/core/error-message";
import { formatMoney, formatNumber, formatTime } from "@/core/format";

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
      {!history.data && <Waiting on={history} />}
      {history.data && entries.length === 0 && <Empty>Nothing happened yet.</Empty>}
      <ul aria-label="History" className="divide-y text-sm">
        {entries.map((entry) => (
          <li key={entry.id} className="space-y-1 py-3 wrap-anywhere">
            <p>
              <span className="font-medium">{entry.personName ?? (entry.byApp ? "The app" : "Former member")}</span> {tell(entry)}
              <span className="text-muted-foreground"> · {formatTime(entry.createdAt)}</span>
            </p>
            <ul className="text-muted-foreground">
              {entry.changes
                .filter((change) => change !== fileOf(entry))
                .map((change) => describe(entry.action, change))
                .filter(Boolean)
                .map((line) => (
                  <li key={line}>{line}</li>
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

type Entry = Pick<Schemas["HistoryEntry"], "action" | "table" | "recordName" | "changes">;

/** What somebody did, in the words of the app: `added the item “Lamp”`. */
export function tell(entry: Entry) {
  const verb = entry.action === "created" ? "added" : entry.action;
  const file = fileOf(entry);
  if (file?.hidden) {
    return `${verb} a file`;
  }
  if (file) {
    return `${verb} the file “${String(file.after ?? file.before)}”`;
  }
  const kind = one(words(entry.table));
  return entry.recordName ? `${verb} the ${kind} “${entry.recordName}”` : `${verb} ${/^[aeiou]/.test(kind) ? "an" : "a"} ${kind}`;
}

/** The file that somebody added or deleted, when the entry is about nothing else, as with `item_files`. */
const fileOf = (entry: Entry) =>
  entry.action !== "changed" && !entry.recordName ? entry.changes.find((change) => change.field === "file") : undefined;

/** Tables have the plural of an English word as their name: `companies`, `addresses`, `items`. */
const one = (kind: string) => kind.replace(/ies$/, "y").replace(/(ss|sh|ch|x)es$/, "$1").replace(/([^s])s$/, "$1");

function describe(action: string, { field, before, after, hidden }: Schemas["HistoryChange"]) {
  const name = words(field.replace(/_(cents|percent|at|id)$/, ""));
  const label = name.charAt(0).toUpperCase() + name.slice(1);
  if (hidden || /_(id|by)$/.test(field)) {
    return `${label} changed`;
  }
  if (action === "changed") {
    return `${label}: ${show(field, before)} → ${show(field, after)}`;
  }
  // A new record with an empty note is nothing to tell.
  const value = action === "created" ? after : before;
  return isEmpty(value) ? "" : `${label}: ${show(field, value)}`;
}

const isEmpty = (value: unknown) => value === null || value === undefined || value === "";

const words = (name: string) => name.replaceAll("_", " ");

/** The name of a column tells what is in it: `price_cents`, `discount_percent`, `paid_at`. */
export function show(field: string, value: unknown): string {
  if (isEmpty(value)) {
    return "nothing";
  }
  if (typeof value === "number" && field.endsWith("_cents")) {
    return formatMoney(value);
  }
  if (typeof value === "number" && field.endsWith("_percent")) {
    return `${value}%`;
  }
  if (typeof value === "string" && field.endsWith("_at")) {
    return formatTime(value);
  }
  if (typeof value === "number") {
    return formatNumber(value);
  }
  if (typeof value === "boolean") {
    return value ? "yes" : "no";
  }
  return typeof value === "string" ? value : JSON.stringify(value);
}
