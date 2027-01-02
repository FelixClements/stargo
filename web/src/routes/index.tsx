import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link, Navigate } from "@tanstack/react-router";
import { meQuery } from "@/core/queries";
import { Title } from "@/core/section";
import { NewTeam } from "@/core/team/new-team";

export const Route = createFileRoute("/")({ component: StartPage });

/** Goes to the first team. */
function StartPage() {
  const me = useQuery(meQuery).data;
  const [team] = me?.teams ?? [];
  if (!team) {
    return (
      <>
        <Title name="You are not in a team" />
        <p>You have an account, but everything in this app belongs to a team. That is why you see nothing here.</p>
        <p>
          {me?.sharedTeam && "Were you in the team before? Then somebody removed you from it. "}
          Ask an owner or a manager of a team to invite <strong className="wrap-anywhere">{me?.email}</strong>. The email that you then get has a
          link to join{me?.mayMakeTeam && ". You can also make a team of your own"}.
        </p>
        {me?.mayMakeTeam && <NewTeam />}
        <p className="text-muted-foreground text-sm">
          Do you not need this account any more? You can delete it on the page of{" "}
          <Link to="/account" className="underline">
            your account
          </Link>
          .
        </p>
      </>
    );
  }
  return <Navigate to="/t/$teamId" params={{ teamId: team.id }} replace />;
}
