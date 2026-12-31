import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Navigate } from "@tanstack/react-router";
import { meQuery } from "@/core/queries";

export const Route = createFileRoute("/")({ component: StartPage });

/** Goes to the first team. */
function StartPage() {
  const [team] = useQuery(meQuery).data?.teams ?? [];
  if (!team) {
    return <p>You are not in a team yet. Ask somebody to add you.</p>;
  }
  return <Navigate to="/t/$teamId" params={{ teamId: team.id }} replace />;
}
