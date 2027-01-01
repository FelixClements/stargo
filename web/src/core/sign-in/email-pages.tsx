import { Link } from "@tanstack/react-router";
import { type ReactNode, useState } from "react";
import { Button } from "@/components/ui/button";
import { api, unwrap } from "@/core/client";
import { Field, Form } from "@/core/form";
import { Panel } from "./public-layout";

export function NewAccountPage() {
  return (
    <EmailPage
      title="Make an account"
      send={(email) => unwrap(api.POST("/api/v1/sign-in/new-account", { body: { email } }))}
      explanation="You get an email with a link. After that, you choose a password."
      sent="Open the link in that email to finish your account. It works for 24 hours."
    />
  );
}

export function ForgottenPasswordPage() {
  return (
    <EmailPage
      title="Choose a new password"
      send={(email) => unwrap(api.POST("/api/v1/sign-in/forgotten-password", { body: { email } }))}
      explanation="You get an email with a link to choose a new password."
      sent="If there is an account with this address, it has a link to choose a new password. It works for 1 hour."
    />
  );
}

/** Never tells whether there is an account: only the owner of the address may know. */
function EmailPage(props: { title: string; explanation: string; sent: ReactNode; send: (email: string) => Promise<unknown> }) {
  const [sentTo, setSentTo] = useState("");
  return (
    <Panel title={sentTo ? "Look at your email" : props.title}>
      {sentTo ? (
        <>
          <p>
            We sent an email to <strong className="wrap-anywhere">{sentTo}</strong>. {props.sent}
          </p>
          <p className="text-muted-foreground text-sm">Nothing after a few minutes? Look in the folder for spam, and check the address.</p>
          <Button variant="outline" onClick={() => setSentTo("")}>
            Use another address
          </Button>
        </>
      ) : (
        <Form
          button="Send email"
          send={async (read) => {
            await props.send(read("email"));
            setSentTo(read("email"));
          }}
        >
          <p className="text-muted-foreground text-sm">{props.explanation}</p>
          <Field label="Email address" name="email" type="email" autoComplete="username" maxLength={254} required />
        </Form>
      )}
      <BackToSignIn />
    </Panel>
  );
}

export function BackToSignIn() {
  return (
    <p className="text-sm">
      <Link to="/sign-in" className="underline">
        Back to signing in
      </Link>
    </p>
  );
}
