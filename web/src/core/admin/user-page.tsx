import { useQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Proven } from "@/core/account/proof";
import { api, type Schemas, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { meQuery, useChange } from "@/core/queries";
import { Section } from "@/core/section";
import { roleNames } from "@/core/team/roles";

export function UserPage({ id }: { id: string }) {
  const user = useQuery({
    queryKey: ["users", id],
    queryFn: () => unwrap(api.GET("/api/v1/admin/users/{id}", { params: { path: { id } } })),
  });
  if (!user.data) {
    return user.error ? <ErrorMessage error={user.error} /> : <p>Loading…</p>;
  }
  const { name, email, isAddressChecked, isBlocked, isAdmin, isAdminBySso, hasPassword, sessions, teams, createdAt } = user.data;
  return (
    <>
      <h1 className="text-2xl font-semibold wrap-anywhere">{name || email}</h1>
      <Section title="Account">
        <div className="space-y-2 wrap-anywhere">
          <p>{email}</p>
          {!isAddressChecked && (
            <p>
              <strong>Nobody checked this address.</strong> It can be of somebody else. Make sure who this is before you give any rights.
            </p>
          )}
          <p>
            {isBlocked ? "Blocked" : `Signs in with ${hasPassword ? "a password" : "single sign-on"}`}, since {new Date(createdAt).toLocaleDateString()}, signed in at {sessions}{" "}
            {sessions === 1 ? "place" : "places"}.
          </p>
          <p>
            {isAdmin ? "Administrator" : "Not an administrator"}
            {isAdminBySso && ", because single sign-on says so. Change it there too, or it comes back at the next sign-in"}.
          </p>
          <p className="text-muted-foreground text-sm">Number: {id}</p>
        </div>
      </Section>
      <Section title="Teams">
        {teams.length === 0 && <p>In no team.</p>}
        <ul className="space-y-2">
          {teams.map((team) => (
            <li key={team.id} className="wrap-anywhere">
              {team.name} <span className="text-muted-foreground text-sm">{roleNames[team.role]}</span>
            </li>
          ))}
        </ul>
      </Section>
      <Proven>
        <Section title="Change">
          <Actions user={user.data} />
        </Section>
      </Proven>
    </>
  );
}

function Actions({ user }: { user: Schemas["UserDetails"] }) {
  const isMe = useQuery(meQuery).data?.id === user.id;
  const params = { params: { path: { id: user.id } } };
  const act = useChange((action: () => Promise<unknown>) => action());
  const orphans = user.teams.filter(({ afterDeletion }) => afterDeletion === "needsOwner").map(({ name }) => name);
  const blocking = `Block ${user.name}? This ends everything that is open now, and stops new sign-ins.${
    orphans.length > 0 ? ` Nobody else is owner of ${orphans.join(", ")}.` : ""
  }`;
  const rights = `Make ${user.name} (${user.email}) administrator? An administrator can block everybody and give these rights to others.${
    user.isAddressChecked ? "" : " Nobody checked this address!"
  }`;
  const removing = `Take the rights of ${user.name} away? This also signs them out everywhere.${
    user.isAdminBySso ? " They come back at the next sign-in when single sign-on still says so." : ""
  }`;
  const button = (label: string, question: string, action: () => Promise<unknown>) => (
    <Button variant="outline" disabled={act.isPending} onClick={() => window.confirm(question) && act.mutate(action)}>
      {label}
    </Button>
  );
  return (
    <>
      <ErrorMessage error={act.error} />
      <div className="flex flex-wrap gap-2">
        {user.isBlocked &&
          button("Unblock", `Let ${user.name} in again?`, () => unwrap(api.DELETE("/api/v1/admin/users/{id}/block", params)))}
        {!user.isBlocked && !isMe && button("Block", blocking, () => unwrap(api.PUT("/api/v1/admin/users/{id}/block", params)))}
        {user.sessions > 0 &&
          button("Sign out everywhere", `Sign ${user.name} out on every device?`, () => unwrap(api.DELETE("/api/v1/admin/users/{id}/sessions", params)))}
        {!user.isAdminByApp && !user.isBlocked &&
          button("Make administrator", rights, () => unwrap(api.PUT("/api/v1/admin/users/{id}/administrator", params)))}
        {user.isAdmin &&
          button("Take administrator rights away", removing, () =>
            unwrap(api.DELETE("/api/v1/admin/users/{id}/administrator", params)),
          )}
      </div>
    </>
  );
}
