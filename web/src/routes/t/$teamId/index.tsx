import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { meQuery } from "@/core/queries";
import { useTeam } from "@/core/team/team";

export const Route = createFileRoute("/t/$teamId/")({ component: HomePage });

function HomePage() {
  const { data: me } = useQuery(meQuery);
  const team = useTeam();
  return (
    <>
      <h1 className="text-2xl font-semibold">Welcome, {me?.name}</h1>
      <p className="text-muted-foreground">
        Team: {team.name}. Your role: {team.role}.
      </p>
    </>
  );
}
