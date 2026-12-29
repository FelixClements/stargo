import { Alert, AlertDescription } from "@/components/ui/alert";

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
