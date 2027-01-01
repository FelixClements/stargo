import { api, unwrap } from "@/core/client";
import { History } from "@/core/history";
import { useTeam } from "@/core/team/team";

export function HistoryPage() {
  const { id: teamId } = useTeam();
  return (
    <>
      <h1 className="text-2xl font-semibold">History</h1>
      <p className="text-muted-foreground">What happened in this team in the last year. Only owners and managers see this page.</p>
      <History
        of={["history", teamId]}
        load={(cursor) => unwrap(api.GET("/api/v1/teams/{teamId}/history", { params: { path: { teamId }, query: { cursor } } }))}
      />
    </>
  );
}
