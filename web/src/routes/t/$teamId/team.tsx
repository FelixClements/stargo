import { createFileRoute } from "@tanstack/react-router";
import { TeamPage } from "@/core/team/team-page";

export const Route = createFileRoute("/t/$teamId/team")({
  component: TeamPage,
  staticData: { nav: { label: "Team", order: 10000 } },
});
