import { api, unwrap } from "@/core/client";
import { History } from "@/core/history";
import { Title } from "@/core/section";
import { useTeam } from "@/core/team/team";

export function HistoryPage() {
  const { id: teamId } = useTeam();
  return (
    <>
      <Title name="History" />
      <p className="text-muted-foreground">What happened in this team in the last year. Only owners and managers see this page.</p>
      <History
        of={["history", teamId]}
        load={(cursor) => unwrap(api.GET("/api/v1/teams/{teamId}/history", { params: { path: { teamId }, query: { cursor } } }))}
      />
    </>
  );
}
