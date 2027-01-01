import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/core/client";

/** Shows an error, or nothing when there is none. */
export function ErrorMessage({ error }: { error: Error | null }) {
  if (!error) {
    return null;
  }
  return (
    <Alert variant="destructive">
      <AlertDescription>{error.message}</AlertDescription>
    </Alert>
  );
}

/** What a page shows while it has no data: that it is loading, or why there is nothing. */
export function Waiting({ on }: { on: { error: Error | null; refetch: () => Promise<unknown> } }) {
  if (!on.error) {
    return <output className="text-muted-foreground block animate-pulse">Loading…</output>;
  }
  const mayHelp = !(on.error instanceof ApiError) || on.error.problem.status >= 500;
  return (
    <div className="space-y-4">
      <ErrorMessage error={on.error} />
      {mayHelp && (
        <Button variant="outline" onClick={() => on.refetch()}>
          Try again
        </Button>
      )}
    </div>
  );
}

/** For a list with nothing in it. */
export function Empty({ children }: { children: string }) {
  return <p className="text-muted-foreground rounded-lg border border-dashed p-8 text-center">{children}</p>;
}
