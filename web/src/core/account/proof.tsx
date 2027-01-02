import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { api, type Schemas, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { accountQuery, signInQuery, useChange } from "@/core/queries";
import { Section } from "@/core/section";

/** Shows its content only shortly after a sign-in, and otherwise asks who is there. The server decides. */
export function Proven({ children }: { children: ReactNode }) {
  const account = useQuery(accountQuery);
  if (!account.data) {
    return <ErrorMessage error={account.error} />;
  }
  return account.data.isProven ? children : <Prove account={account.data} />;
}

function Prove({ account }: { account: Schemas["Account"] }) {
  const options = useQuery(signInQuery).data;
  const withPassword = useChange((password: string) => unwrap(api.POST("/api/v1/account/proof/password", { body: { password } })));
  // The sign-in service sends the browser back to the page of the account.
  const elsewhere = useChange(async () => window.location.assign((await unwrap(api.POST("/api/v1/account/proof/sso"))).url));
  return (
    <Section title="First show that it is you">
      <p>Somebody else could be using this device. So important changes need a new sign-in, just before. It counts for 10 minutes.</p>
      {options?.email && account.hasPassword && (
        <form onSubmit={onSubmit((read) => withPassword.mutate(read("password")))} className="space-y-4">
          <input type="hidden" autoComplete="username" value={account.email} />
          <Field label="Your password" name="password" type="password" autoComplete="current-password" maxLength={128} required />
          <ErrorMessage error={withPassword.error} />
          <Button type="submit" disabled={withPassword.isPending}>
            Continue
          </Button>
        </form>
      )}
      {options?.sso && !account.hasPassword && (
        <>
          <ErrorMessage error={elsewhere.error} />
          <Button variant="outline" disabled={elsewhere.isPending} onClick={() => elsewhere.mutate()}>
            Sign in again with single sign-on
          </Button>
        </>
      )}
    </Section>
  );
}
