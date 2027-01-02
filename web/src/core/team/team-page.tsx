import { queryOptions, useQuery } from "@tanstack/react-query";
import { useId } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { api, type Schemas, unwrap } from "@/core/client";
import { ConfirmButton } from "@/core/dialog";
import { ErrorMessage, Waiting } from "@/core/error-message";
import { Field, Form } from "@/core/form";
import { formatDate } from "@/core/format";
import { meQuery, signInQuery, useChange } from "@/core/queries";
import { Section, Title, TypeToConfirm } from "@/core/section";
import { Rows } from "@/core/table";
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

/** The people in the team. Only pages that somebody may use are shown, but the server decides. */
export function TeamPage() {
  const team = useTeam();
  const canManage = team.role !== "member";
  const mayMakeTeam = useQuery(meQuery).data?.mayMakeTeam;
  const canInvite = useQuery(signInQuery).data?.mail;
  return (
    <>
      <Title name={team.name} />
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

function Members() {
  const team = useTeam();
  const me = useQuery(meQuery).data;
  const members = useQuery(membersQuery(team.id));
  if (!members.data) {
    return <Waiting on={members} />;
  }
  return (
    <Rows
      rows={members.data.members.map((member) => ({ ...member, id: member.userId, isMe: member.userId === me?.id }))}
      columns={[
        {
          label: "Name",
          show: ({ name, email, isMe }) => (
            <>
              <p className="font-medium">
                {name}
                {isMe && " (you)"}
              </p>
              <p className="text-muted-foreground">{email}</p>
            </>
          ),
        },
        { label: "Role", show: (member) => <MemberRole member={member} /> },
        { label: "In the team", right: true, show: (member) => <Removal member={member} /> },
      ]}
    />
  );
}

type Member = Schemas["TeamMember"] & { isMe: boolean };

function MemberRole({ member }: { member: Member }) {
  const team = useTeam();
  const params = { path: { teamId: team.id, id: member.userId } };
  const change = useChange(
    (role: Role) => unwrap(api.PUT("/api/v1/teams/{teamId}/members/{id}", { params, body: { role } })),
    `The role of ${member.name} is changed.`,
  );
  if (!member.mayChange) {
    return roleNames[member.role];
  }
  return (
    <>
      <RoleChoice
        aria-label={`Role of ${member.name}`}
        roles={rolesToGive(team.role)}
        value={member.role}
        disabled={change.isPending}
        onChange={(event) => change.mutate(event.target.value as Role)}
      />
      <ErrorMessage error={change.error} />
    </>
  );
}

function Removal({ member: { userId, name, isMe, mayChange } }: { member: Member }) {
  const team = useTeam();
  const remove = useChange(
    async () => {
      await unwrap(api.DELETE("/api/v1/teams/{teamId}/members/{id}", { params: { path: { teamId: team.id, id: userId } } }));
      if (isMe) {
        window.location.assign("/");
      }
    },
    `${name} is not in the team any more.`,
  );
  if (!mayChange && !isMe) {
    return "";
  }
  return (
    <>
      <ConfirmButton
        size="sm"
        aria-label={isMe ? "Leave the team" : `Remove ${name}`}
        question={isMe ? `Leave the team ${team.name}?` : `Remove ${name} from the team ${team.name}?`}
        explanation={isMe ? "To come back, you need a new invitation." : "What they made stays."}
        disabled={remove.isPending}
        act={() => remove.mutate()}
      >
        {isMe ? "Leave" : "Remove"}
      </ConfirmButton>
      <ErrorMessage error={remove.error} />
    </>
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
  return (
    <Form
      button="Send invitation"
      send={(read) =>
        unwrap(
          api.POST("/api/v1/teams/{teamId}/invitations", {
            params: { path: { teamId: team.id } },
            body: { email: read("email"), role: read("role") as Role },
          }),
        )
      }
      done="Invitation sent."
    >
      <Field label="Email address" name="email" type="email" autoComplete="off" maxLength={254} required />
      <div className="space-y-2">
        <Label htmlFor={id}>Role</Label>
        <RoleChoice id={id} name="role" roles={rolesToGive(team.role)} aria-describedby={`${id}-hint`} />
        <p id={`${id}-hint`} className="text-muted-foreground text-sm">
          A manager can also invite and remove people. An owner can do everything, also delete the team.
        </p>
      </div>
    </Form>
  );
}

function Invitations() {
  const team = useTeam();
  const invitations = useQuery(invitationsQuery(team.id));
  const withdraw = useChange(
    (id: string) => unwrap(api.DELETE("/api/v1/teams/{teamId}/invitations/{id}", { params: { path: { teamId: team.id, id } } })),
    "Invitation withdrawn.",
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
                {roleNames[role]}, invited by {invitedBy}, until {formatDate(expiresAt)}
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
  return (
    <Form
      button="Save name"
      look="outline"
      send={(read) => unwrap(api.PUT("/api/v1/teams/{teamId}", { params: { path: { teamId: team.id } }, body: { name: read("name") } }))}
      done="Name saved."
    >
      <Field label="Name of this team" name="name" autoComplete="off" maxLength={100} defaultValue={team.name} required />
    </Form>
  );
}

function DeleteTeam() {
  const team = useTeam();
  return (
    <TypeToConfirm
      warning="This deletes the team and all its data, for everybody, for good."
      word={team.name}
      button="Delete team"
      act={async () => {
        await unwrap(api.DELETE("/api/v1/teams/{teamId}", { params: { path: { teamId: team.id } } }));
        window.location.assign("/");
      }}
    />
  );
}
