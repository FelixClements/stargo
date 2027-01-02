import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Pages } from "@/core/pages";
import { meQuery } from "@/core/queries";

export function UsersPage() {
  const [query, setQuery] = useState({ search: "", page: 1, pageSize: 25 });
  const sharedTeam = useQuery(meQuery).data?.sharedTeam;
  const users = useQuery({
    queryKey: ["users", query],
    queryFn: () => unwrap(api.GET("/api/v1/admin/users", { params: { query } })),
    placeholderData: keepPreviousData,
  });
  return (
    <>
      <h1 className="text-2xl font-semibold">Users</h1>
      {sharedTeam && (
        <p>
          Everybody who is new joins the same team. There can be{" "}
          <Link to="/teams" className="underline">
            other teams
          </Link>{" "}
          too.
        </p>
      )}
      <Input
        type="search"
        aria-label="Search"
        placeholder="Search by name, email address or number"
        maxLength={200}
        value={query.search}
        onChange={(event) => setQuery({ ...query, search: event.target.value, page: 1 })}
      />
      <ErrorMessage error={users.error} />
      {users.isPending && <p>Loading…</p>}
      {users.data?.count === 0 && <p className="text-muted-foreground">Nothing found.</p>}
      {users.data && users.data.count > 0 && (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Since</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {users.data.users.map(({ id, name, email, isAdmin, isBlocked, createdAt }) => (
              <TableRow key={id}>
                <TableCell className="min-w-40 whitespace-normal wrap-anywhere">
                  <Link to="/users/$userId" params={{ userId: id }} className="font-medium underline">
                    {name || email || id}
                  </Link>
                  {isAdmin && " (administrator)"}
                  {isBlocked && " (blocked)"}
                  <p className="text-muted-foreground">{email}</p>
                </TableCell>
                <TableCell>{new Date(createdAt).toLocaleDateString()}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <Pages count={users.data?.count ?? 0} query={query} show={(page) => setQuery({ ...query, page })} />
    </>
  );
}
