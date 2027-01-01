import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { meQuery } from "@/core/queries";
import { Title } from "@/core/section";
import { useTeam } from "@/core/team/team";

export const Route = createFileRoute("/t/$teamId/")({ component: HomePage });

function HomePage() {
  const { data: me } = useQuery(meQuery);
  const team = useTeam();
  return (
    <>
      <Title name={`Welcome, ${me?.name}`} />
      <p className="text-muted-foreground">
        Team: {team.name}. Your role: {team.role}.
      </p>
    </>
  );
}
