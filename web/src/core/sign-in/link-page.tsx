import { useMutation, useQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { api, linkToken, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { BackToSignIn } from "./email-pages";
import { Panel } from "./public-layout";

/** Where a link in an email goes. */
export function LinkPage() {
  const token = linkToken();
  const link = useQuery({
    queryKey: ["link", token],
    queryFn: () => unwrap(api.POST("/api/v1/sign-in/link", { body: { token } })),
    staleTime: Number.POSITIVE_INFINITY,
    enabled: token !== "",
  });
  if (!token) {
    return <OpenLinkAgain />;
  }
  if (!link.data) {
    return link.error ? (
      <Panel title="This does not work">
        <ErrorMessage error={link.error} />
        <BackToSignIn />
      </Panel>
    ) : (
      <p>Loading…</p>
    );
  }
  const { email, newAccount } = link.data;
  return (
    <Panel title={newAccount ? "Finish your account" : "Choose a new password"}>
      <PasswordForm
        email={email}
        withName={newAccount}
        button={newAccount ? "Make account" : "Save password"}
        save={({ name, password }) =>
          newAccount
            ? unwrap(api.POST("/api/v1/sign-in/link/new-account", { body: { token, name, password } }))
            : unwrap(api.POST("/api/v1/sign-in/link/new-password", { body: { token, password } }))
        }
      />
      {!newAccount && <p className="text-muted-foreground text-sm">This also signs you out on all other devices.</p>}
    </Panel>
  );
}

/** The page was loaded again, and the app does not keep the secret. */
export function OpenLinkAgain() {
  return (
    <Panel title="Open the link again">
      <p>For your safety, this page works only when you come from the link in your email. Open that link again.</p>
      <BackToSignIn />
    </Panel>
  );
}

/** Chooses a password. Afterwards, the person is signed in. */
export function PasswordForm(props: {
  email: string;
  withName: boolean;
  button: string;
  save: (choice: { name: string; password: string }) => Promise<unknown>;
}) {
  const save = useMutation({ mutationFn: props.save, onSuccess: () => window.location.assign("/") });
  return (
    <form onSubmit={onSubmit((read) => save.mutate({ name: read("name"), password: read("password") }))} className="space-y-4">
      {/* Password managers store it with the password. */}
      <Field label="Email address" name="email" type="email" autoComplete="username" value={props.email} readOnly />
      {props.withName && <Field label="Your name" name="name" autoComplete="name" maxLength={100} required />}
      <Field
        label="Password"
        name="password"
        type="password"
        autoComplete="new-password"
        minLength={12}
        maxLength={128}
        hint="At least 12 characters. A few words that only you would put together work well."
        required
      />
      <ErrorMessage error={save.error} />
      <Button type="submit" className="w-full" disabled={save.isPending}>
        {props.button}
      </Button>
    </form>
  );
}
