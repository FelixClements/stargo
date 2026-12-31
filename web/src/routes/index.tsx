import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Navigate } from "@tanstack/react-router";
import { meQuery } from "@/core/queries";
import { NewTeam } from "@/core/team/new-team";

export const Route = createFileRoute("/")({ component: StartPage });

/** Goes to the first team. */
function StartPage() {
  const me = useQuery(meQuery).data;
  const [team] = me?.teams ?? [];
  if (!team) {
    return (
      <>
        <h1 className="text-2xl font-semibold">You are not in a team yet</h1>
        <p className="text-muted-foreground">Ask somebody to invite you{me?.mayMakeTeam && ", or make a team of your own"}.</p>
        {me?.mayMakeTeam && <NewTeam />}
      </>
    );
  }
  return <Navigate to="/t/$teamId" params={{ teamId: team.id }} replace />;
}
