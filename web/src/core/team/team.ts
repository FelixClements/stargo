import { useQuery } from "@tanstack/react-query";
import { useParams } from "@tanstack/react-router";
import type { Schemas } from "@/core/client";
import { meQuery } from "@/core/queries";

/** The team in the address, for pages in routes/t/$teamId. Its layout shows them only to people in the team. */
export function useTeam(): Schemas["MyTeam"] {
  const { teamId } = useParams({ strict: false });
  const team = useQuery(meQuery).data?.teams.find(({ id }) => id === teamId);
  if (!team) {
    throw new Error("useTeam only works on a page in routes/t/$teamId.");
  }
  return team;
}
