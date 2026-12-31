import { createFileRoute } from "@tanstack/react-router";
import { TeamsPage } from "@/core/admin/teams-page";

export const Route = createFileRoute("/teams")({ component: TeamsPage });
