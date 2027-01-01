import { useQuery } from "@tanstack/react-query";
import { newPassword } from "@/core/account/new-password";
import { api, linkToken, unwrap } from "@/core/client";
import { Waiting } from "@/core/error-message";
import { Field, Form } from "@/core/form";
import { BackToSignIn } from "./email-pages";
import { Panel } from "./public-layout";

/** Where a link in an email goes. */
export function LinkPage() {
  const token = linkToken();
  const link = useQuery({
    queryKey: ["link", token],
    queryFn: () => unwrap(api.POST("/api/v1/sign-in/link", { body: { token } })),
    staleTime: "static",
    enabled: token !== "",
  });
  if (!token) {
    return <OpenLinkAgain />;
  }
  if (!link.data) {
    return (
      <Panel title={link.error ? "This does not work" : "One moment"}>
        <Waiting on={link} />
        <BackToSignIn />
      </Panel>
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
  return (
    <Form
      button={props.button}
      send={async (read) => {
        await props.save({ name: read("name"), password: read("password") });
        window.location.assign("/");
      }}
    >
      {/* Password managers store it with the password. */}
      <Field label="Email address" name="email" type="email" autoComplete="username" value={props.email} readOnly />
      {props.withName && <Field label="Your name" name="name" autoComplete="name" maxLength={100} required />}
      <Field label="Password" {...newPassword} />
    </Form>
  );
}
