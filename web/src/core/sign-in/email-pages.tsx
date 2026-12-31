import { useMutation } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { api, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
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
  const request = useMutation({ mutationFn: props.send });
  return (
    <Panel title={request.isSuccess ? "Look at your email" : props.title}>
      {request.isSuccess ? (
        <>
          <p>
            We sent an email to <strong className="wrap-anywhere">{request.variables}</strong>. {props.sent}
          </p>
          <p className="text-muted-foreground text-sm">Nothing after a few minutes? Look in the folder for spam, and check the address.</p>
          <Button variant="outline" onClick={() => request.reset()}>
            Use another address
          </Button>
        </>
      ) : (
        <form onSubmit={onSubmit((read) => request.mutate(read("email")))} className="space-y-4">
          <p className="text-muted-foreground text-sm">{props.explanation}</p>
          <Field label="Email address" name="email" type="email" autoComplete="username" maxLength={254} required />
          <ErrorMessage error={request.error} />
          <Button type="submit" className="w-full" disabled={request.isPending}>
            Send email
          </Button>
        </form>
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
