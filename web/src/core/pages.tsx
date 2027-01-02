import { Button } from "@/components/ui/button";

/** Goes through the pages of a table. It shows nothing when everything fits on one page. */
export function Pages({ count, query, show }: { count: number; query: { page: number; pageSize: number }; show: (page: number) => void }) {
  const pages = Math.ceil(count / query.pageSize);
  if (pages <= 1) {
    return null;
  }
  return (
    <div className="flex items-center gap-3 text-sm">
      <Button variant="outline" size="sm" disabled={query.page <= 1} onClick={() => show(query.page - 1)}>
        Previous
      </Button>
      Page {query.page} of {pages}
      <Button variant="outline" size="sm" disabled={query.page >= pages} onClick={() => show(query.page + 1)}>
        Next
      </Button>
    </div>
  );
}
