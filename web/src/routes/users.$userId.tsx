import { createFileRoute } from "@tanstack/react-router";
import { UserPage } from "@/core/admin/user-page";

export const Route = createFileRoute("/users/$userId")({ component: Page });

function Page() {
  return <UserPage id={Route.useParams().userId} />;
}
