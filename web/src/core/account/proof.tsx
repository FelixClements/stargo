import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { api, type Schemas, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { accountQuery, signInQuery, useChange } from "@/core/queries";
import { Section } from "@/core/section";

/** Goes to the sign-in service, which sends the browser back to the page of the account. */
export const goThere = ({ url }: Schemas["GoToSignIn"]) => window.location.assign(url);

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
  const elsewhere = useChange(async () => goThere(await unwrap(api.POST("/api/v1/account/proof/sso"))));
  return (
    <Section title="First show that it is you">
      <p>You signed in some time ago. Somebody else could be using this device, so important changes need a new sign-in. It counts for 10 minutes.</p>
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
      {options?.sso && account.hasSso && (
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
