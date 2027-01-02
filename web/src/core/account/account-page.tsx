import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { type Appearance, api, appearance, type Schemas, setAppearance, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { accountQuery, signInQuery, useChange } from "@/core/queries";
import { Section, TypeToConfirm } from "@/core/section";
import { roleNames } from "@/core/team/roles";
import { Proven } from "./proof";
import { newPassword } from "./new-password";

type Account = Schemas["Account"];

export function AccountPage() {
  const account = useQuery(accountQuery);
  const options = useQuery(signInQuery);
  if (!account.data || !options.data) {
    return account.error || options.error ? <ErrorMessage error={account.error ?? options.error} /> : <p>Loading…</p>;
  }
  const hasPassword = options.data.email && account.data.hasPassword;
  return (
    <>
      <h1 className="text-2xl font-semibold">Your account</h1>
      <Section title="Name">
        {hasPassword ? (
          <Rename name={account.data.name} />
        ) : (
          <p className="wrap-anywhere">
            You are {account.data.name}, with the address {account.data.email}. That comes from single sign-on, so change it there.
          </p>
        )}
      </Section>
      <Section title="Appearance">
        <AppearanceChoice />
      </Section>
      <Section title="Teams">
        <Teams teams={account.data.teams} />
      </Section>
      <Section title="Where you are signed in">
        <Sessions sessions={account.data.sessions} />
      </Section>
      <Proven>
        {hasPassword && (
          <>
            <Section title="Email address">
              <Address now={account.data.email} />
            </Section>
            <Section title="Password">
              <Password />
            </Section>
          </>
        )}
        <Section title="Delete your account">
          <DeleteAccount account={account.data} />
        </Section>
      </Proven>
    </>
  );
}

function Rename({ name }: { name: string }) {
  const rename = useChange((to: string) => unwrap(api.PUT("/api/v1/account/name", { body: { name: to } })));
  return (
    <form onSubmit={onSubmit((read) => rename.mutate(read("name")))} className="space-y-4">
      <Field label="Your name" name="name" autoComplete="name" maxLength={100} defaultValue={name} required />
      <ErrorMessage error={rename.error} />
      <Button type="submit" variant="outline" disabled={rename.isPending}>
        Save name
      </Button>
      {rename.isSuccess && <output className="block">Saved.</output>}
    </form>
  );
}

function AppearanceChoice() {
  const id = useId();
  const [chosen, setChosen] = useState(appearance);
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>Light or dark, in this browser</Label>
      <select
        id={id}
        className="h-9 rounded-md border bg-transparent px-2 text-sm"
        value={chosen}
        onChange={(event) => {
          const next = event.target.value as Appearance;
          setAppearance(next);
          setChosen(next);
        }}
      >
        <option value="system">Same as this device</option>
        <option value="light">Light</option>
        <option value="dark">Dark</option>
      </select>
    </div>
  );
}

function Teams({ teams }: { teams: Account["teams"] }) {
  if (teams.length === 0) {
    return <p>You are not in a team.</p>;
  }
  return (
    <ul className="space-y-2">
      {teams.map(({ id, name, role }) => (
        <li key={id} className="wrap-anywhere">
          <Link to="/t/$teamId/team" params={{ teamId: id }} className="underline">
            {name}
          </Link>{" "}
          <span className="text-muted-foreground text-sm">{roleNames[role]}</span>
        </li>
      ))}
    </ul>
  );
}

function Sessions({ sessions }: { sessions: Account["sessions"] }) {
  const end = useChange((id: string) => unwrap(api.DELETE("/api/v1/account/sessions/{id}", { params: { path: { id } } })));
  const endOthers = useChange(() => unwrap(api.DELETE("/api/v1/account/sessions")));
  return (
    <>
      <ErrorMessage error={end.error ?? endOthers.error} />
      <ul className="divide-y">
        {sessions.map(({ id, device, seenAt, isCurrent }) => (
          <li key={id} className="flex flex-wrap items-center justify-between gap-2 py-3">
            <div>
              <p className="font-medium">
                {device || "Unknown device"}
                {isCurrent && " (this one)"}
              </p>
              <p className="text-muted-foreground text-sm">Last used {new Date(seenAt).toLocaleString()}</p>
            </div>
            {!isCurrent && (
              <Button variant="outline" size="sm" aria-label={`Sign out ${device || "unknown device"}`} disabled={end.isPending} onClick={() => end.mutate(id)}>
                Sign out
              </Button>
            )}
          </li>
        ))}
      </ul>
      {sessions.length > 1 && (
        <Button variant="outline" disabled={endOthers.isPending} onClick={() => endOthers.mutate()}>
          Sign out everywhere else
        </Button>
      )}
    </>
  );
}

function Address({ now }: { now: string }) {
  const change = useChange((email: string) => unwrap(api.POST("/api/v1/account/address", { body: { email } })));
  if (change.isSuccess) {
    return (
      <output className="block wrap-anywhere">
        We sent an email to <strong>{change.variables}</strong>. Open the link in it within an hour, in this browser. Until then, nothing changes.
      </output>
    );
  }
  return (
    <form onSubmit={onSubmit((read) => change.mutate(read("email")))} className="space-y-4">
      <p className="wrap-anywhere">
        Your address is {now}. For another one, we first send a link to it.
      </p>
      <Field label="New email address" name="email" type="email" autoComplete="email" maxLength={254} required />
      <ErrorMessage error={change.error} />
      <Button type="submit" variant="outline" disabled={change.isPending}>
        Send link
      </Button>
    </form>
  );
}

function Password() {
  const change = useChange((password: string) => unwrap(api.PUT("/api/v1/account/password", { body: { password } })));
  return (
    <form
      onSubmit={onSubmit((read, form) => change.mutate(read("password"), { onSuccess: () => form.reset() }))}
      className="space-y-4"
    >
      <Field label="New password" {...newPassword} />
      <ErrorMessage error={change.error} />
      <Button type="submit" variant="outline" disabled={change.isPending}>
        Save password
      </Button>
      <output className="text-muted-foreground block text-sm">
        {change.isSuccess ? "Saved. You are signed out everywhere else." : "This also signs you out everywhere else."}
      </output>
    </form>
  );
}

function DeleteAccount({ account }: { account: Account }) {
  const which = (fate: Schemas["AfterDeletion"]) => account.teams.filter(({ afterDeletion }) => afterDeletion === fate);
  const [needOwner, go, stay] = [which("needsOwner"), which("goes"), which("stays")];
  const names = (teams: Account["teams"]) => <strong className="wrap-anywhere">{teams.map(({ name }) => name).join(", ")}</strong>;
  if (needOwner.length > 0) {
    return (
      <p>You are the only owner of {names(needOwner)}. First make somebody else owner on the page of the team, or delete the team.</p>
    );
  }
  return (
    <>
      {go.length > 0 && (
        <p>
          Nobody else is in {names(go)}. So this <strong>also deletes {go.length > 1 ? "these teams" : "this team"} with all data</strong>.
        </p>
      )}
      {stay.length > 0 && <p>{names(stay)} goes on without you. What you made there stays, without your name.</p>}
      {!account.hasPassword && <p>Signing in with single sign-on afterwards makes a new, empty account.</p>}
      <TypeToConfirm
        warning="This deletes your account for good."
        word={account.email}
        button="Delete my account"
        act={async () => {
          await unwrap(api.POST("/api/v1/account/deletion", { body: { teams: go.map(({ id }) => id) } }));
          window.location.assign("/sign-in");
        }}
      />
    </>
  );
}
