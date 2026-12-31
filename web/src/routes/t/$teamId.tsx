import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Outlet } from "@tanstack/react-router";
import { meQuery } from "@/core/queries";

export const Route = createFileRoute("/t/$teamId")({ component: TeamLayout });

function TeamLayout() {
  const { teamId } = Route.useParams();
  const teams = useQuery(meQuery).data?.teams ?? [];
  return teams.some((team) => team.id === teamId) ? <Outlet /> : <p>This team does not exist, or you are not in it.</p>;
}
