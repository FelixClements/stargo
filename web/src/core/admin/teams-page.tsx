import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Proven } from "@/core/account/proof";
import { api, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Pages } from "@/core/pages";
import { queryClient } from "@/core/queries";
import { TypeToConfirm } from "@/core/section";

/** In an app where everybody joins one team, this shows the others, such as those from before that setting. */
export function TeamsPage() {
  const [query, setQuery] = useState({ search: "", page: 1, pageSize: 25 });
  const [chosen, setChosen] = useState<string>();
  const teams = useQuery({
    queryKey: ["teams", query],
    queryFn: () => unwrap(api.GET("/api/v1/admin/teams", { params: { query } })),
    placeholderData: keepPreviousData,
  });
  return (
    <>
      <h1 className="text-2xl font-semibold">Other teams</h1>
      <p>These teams are not the one that everybody joins. Their owners can invite people from outside. You see their names and how many people are in them, not their data.</p>
      <Input
        type="search"
        aria-label="Search"
        placeholder="Search by name"
        maxLength={200}
        value={query.search}
        onChange={(event) => setQuery({ ...query, search: event.target.value, page: 1 })}
      />
      <ErrorMessage error={teams.error} />
      {teams.data?.count === 0 && <p className="text-muted-foreground">Nothing found.</p>}
      <ul className="divide-y">
        {teams.data?.teams.map((team) => (
          <li key={team.id} className="flex flex-wrap items-center justify-between gap-2 py-3">
            <div className="wrap-anywhere">
              <p className="font-medium">{team.name}</p>
              <p className="text-muted-foreground text-sm">
                {team.people} {team.people === 1 ? "person" : "people"}, since {new Date(team.createdAt).toLocaleDateString()}
              </p>
            </div>
            <Button variant="outline" size="sm" aria-label={`Delete ${team.name}`} onClick={() => setChosen(team.id)}>
              Delete
            </Button>
            {chosen === team.id && (
              <div className="w-full">
                <Proven>
                  <TypeToConfirm
                    warning={`This deletes the team and all its data for ${team.people} ${team.people === 1 ? "person" : "people"}, for good. Tell them first.`}
                    word={team.name}
                    button="Delete team"
                    act={async () => {
                      await unwrap(api.DELETE("/api/v1/admin/teams/{id}", { params: { path: { id: team.id } } }));
                      await queryClient.invalidateQueries();
                    }}
                  />
                </Proven>
              </div>
            )}
          </li>
        ))}
      </ul>
      <Pages count={teams.data?.count ?? 0} query={query} show={(page) => setQuery({ ...query, page })} />
    </>
  );
}
