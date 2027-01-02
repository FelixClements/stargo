import { createFileRoute } from "@tanstack/react-router";
import { HistoryPage } from "@/core/team/history-page";

export const Route = createFileRoute("/t/$teamId/history")({
  component: HistoryPage,
  staticData: { nav: { label: "History", order: 10010, managersOnly: true } },
});
