import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api, type Schemas, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { meQuery, signInQuery } from "@/core/queries";
import { useTeam } from "@/core/team/team";
import { NewTeam } from "./new-team";
import { type Role, roleNames, rolesToGive } from "./roles";

const membersQuery = (teamId: string) =>
  queryOptions({
    queryKey: ["members", teamId],
    queryFn: () => unwrap(api.GET("/api/v1/teams/{teamId}/members", { params: { path: { teamId } } })),
  });

const invitationsQuery = (teamId: string) =>
  queryOptions({
    queryKey: ["invitations", teamId],
    queryFn: () => unwrap(api.GET("/api/v1/teams/{teamId}/invitations", { params: { path: { teamId } } })),
  });

/** Does something with the team, and then shows how it is now. Also after an error: maybe somebody else changed it. */
function useChange<T>(change: (value: T) => Promise<unknown>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSettled: () => Promise.all([["me"], ["members"], ["invitations"]].map((queryKey) => client.invalidateQueries({ queryKey }))),
  });
}

/** The people in the team. Only pages that somebody may use are shown, but the server decides. */
export function TeamPage() {
  const team = useTeam();
  const canManage = team.role !== "member";
  const mayMakeTeam = useQuery(meQuery).data?.mayMakeTeam;
  const canInvite = useQuery(signInQuery).data?.mail;
  return (
    <>
      <h1 className="text-2xl font-semibold wrap-anywhere">{team.name}</h1>
      <Members />
      {canManage && (
        <Section title="Invitations">
          {canInvite ? <Invite /> : <p>This app cannot send email, so nobody can be invited. Tell the person who runs it.</p>}
          <Invitations />
        </Section>
      )}
      {team.role === "owner" && (
        <Section title="Name">
          <Rename />
        </Section>
      )}
      {mayMakeTeam && (
        <Section title="Another team">
          <NewTeam />
        </Section>
      )}
      {team.role === "owner" && (
        <Section title="Delete this team">
          <DeleteTeam />
        </Section>
      )}
    </>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-6">{children}</CardContent>
    </Card>
  );
}

function Members() {
  const team = useTeam();
  const members = useQuery(membersQuery(team.id));
  if (!members.data) {
    return members.error ? <ErrorMessage error={members.error} /> : <p>Loading…</p>;
  }
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <TableHead>Role</TableHead>
          <TableHead>
            <span className="sr-only">Actions</span>
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {members.data.members.map((member) => (
          <Member key={member.userId} member={member} />
        ))}
      </TableBody>
    </Table>
  );
}

function Member({ member }: { member: Schemas["TeamMember"] }) {
  const team = useTeam();
  const isMe = useQuery(meQuery).data?.id === member.userId;
  const path = { teamId: team.id, id: member.userId };
  const changeRole = useChange((role: Role) =>
    unwrap(api.PUT("/api/v1/teams/{teamId}/members/{id}", { params: { path }, body: { role } })),
  );
  const remove = useChange(async () => {
    await unwrap(api.DELETE("/api/v1/teams/{teamId}/members/{id}", { params: { path } }));
    if (isMe) {
      window.location.assign("/");
    }
  });
  const question = isMe
    ? `Leave the team ${team.name}? To come back, you need a new invitation.`
    : `Remove ${member.name} from the team ${team.name}?`;
  return (
    <TableRow>
      <TableCell className="min-w-32 whitespace-normal wrap-anywhere">
        <p className="font-medium">
          {member.name}
          {isMe && " (you)"}
        </p>
        <p className="text-muted-foreground">{member.email}</p>
        <ErrorMessage error={changeRole.error ?? remove.error} />
      </TableCell>
      <TableCell>
        {member.mayChange ? (
          <RoleChoice
            aria-label={`Role of ${member.name}`}
            roles={rolesToGive(team.role)}
            value={member.role}
            disabled={changeRole.isPending}
            onChange={(event) => changeRole.mutate(event.target.value as Role)}
          />
        ) : (
          roleNames[member.role]
        )}
      </TableCell>
      <TableCell className="text-right">
        {(member.mayChange || isMe) && (
          <Button
            variant="outline"
            size="sm"
            aria-label={isMe ? "Leave the team" : `Remove ${member.name}`}
            disabled={remove.isPending}
            onClick={() => window.confirm(question) && remove.mutate(undefined)}
          >
            {isMe ? "Leave" : "Remove"}
          </Button>
        )}
      </TableCell>
    </TableRow>
  );
}

function RoleChoice({ roles, ...select }: { roles: Role[] } & React.ComponentProps<"select">) {
  return (
    <select className="h-9 rounded-md border bg-transparent px-2 text-sm" {...select}>
      {roles.map((role) => (
        <option key={role} value={role}>
          {roleNames[role]}
        </option>
      ))}
    </select>
  );
}

function Invite() {
  const team = useTeam();
  const id = useId();
  const invite = useChange((body: Schemas["NewInvitation"]) =>
    unwrap(api.POST("/api/v1/teams/{teamId}/invitations", { params: { path: { teamId: team.id } }, body })),
  );
  const submit = onSubmit((read, form) =>
    invite.mutate({ email: read("email"), role: read("role") as Role }, { onSuccess: () => form.reset() }),
  );
  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label="Email address" name="email" type="email" autoComplete="off" maxLength={254} required />
      <div className="space-y-2">
        <Label htmlFor={id}>Role</Label>
        <RoleChoice id={id} name="role" roles={rolesToGive(team.role)} aria-describedby={`${id}-hint`} />
        <p id={`${id}-hint`} className="text-muted-foreground text-sm">
          A manager can also invite and remove people. An owner can do everything, also delete the team.
        </p>
      </div>
      <ErrorMessage error={invite.error} />
      <Button type="submit" disabled={invite.isPending}>
        Send invitation
      </Button>
    </form>
  );
}

function Invitations() {
  const team = useTeam();
  const invitations = useQuery(invitationsQuery(team.id));
  const withdraw = useChange((id: string) =>
    unwrap(api.DELETE("/api/v1/teams/{teamId}/invitations/{id}", { params: { path: { teamId: team.id, id } } })),
  );
  return (
    <>
      <ErrorMessage error={invitations.error ?? withdraw.error} />
      <ul className="divide-y">
        {invitations.data?.invitations.map(({ id, email, role, invitedBy, expiresAt, mayChange }) => (
          <li key={id} className="flex flex-wrap items-center justify-between gap-2 py-3">
            <div className="wrap-anywhere">
              <p className="font-medium">{email}</p>
              <p className="text-muted-foreground text-sm">
                {roleNames[role]}, invited by {invitedBy}, until {new Date(expiresAt).toLocaleDateString()}
              </p>
            </div>
            {mayChange && (
              <Button variant="outline" size="sm" aria-label={`Withdraw ${email}`} disabled={withdraw.isPending} onClick={() => withdraw.mutate(id)}>
                Withdraw
              </Button>
            )}
          </li>
        ))}
      </ul>
    </>
  );
}

function Rename() {
  const team = useTeam();
  const rename = useChange((name: string) =>
    unwrap(api.PUT("/api/v1/teams/{teamId}", { params: { path: { teamId: team.id } }, body: { name } })),
  );
  return (
    <form onSubmit={onSubmit((read) => rename.mutate(read("name")))} className="space-y-4">
      <Field label="Name of this team" name="name" autoComplete="off" maxLength={100} defaultValue={team.name} required />
      <ErrorMessage error={rename.error} />
      <Button type="submit" variant="outline" disabled={rename.isPending}>
        Save name
      </Button>
    </form>
  );
}

function DeleteTeam() {
  const team = useTeam();
  const id = useId();
  const [typed, setTyped] = useState("");
  const remove = useMutation({
    mutationFn: () => unwrap(api.DELETE("/api/v1/teams/{teamId}", { params: { path: { teamId: team.id } } })),
    onSuccess: () => window.location.assign("/"),
  });
  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor={id} className="leading-normal wrap-anywhere">
          This deletes the team and all its data, for everybody, for good. Type {team.name} to confirm.
        </Label>
        <Input id={id} autoComplete="off" value={typed} onChange={(event) => setTyped(event.target.value)} />
      </div>
      <ErrorMessage error={remove.error} />
      <Button variant="destructive" disabled={typed !== team.name || remove.isPending} onClick={() => remove.mutate()}>
        Delete team
      </Button>
    </div>
  );
}
