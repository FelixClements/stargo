import { useMutation, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect } from "react";
import { Button } from "@/components/ui/button";
import { api, safePath, signInElsewhere, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { signInQuery } from "@/core/queries";
import { Panel } from "./public-layout";

export function SignInPage({ next }: { next: string }) {
  const options = useQuery(signInQuery);
  const target = safePath(next);
  const onlyElsewhere = options.data?.email === false;
  const signIn = useMutation({
    mutationFn: (body: { email: string; password: string }) => unwrap(api.POST("/api/v1/sign-in/password", { body })),
    // Loads the page again, so nothing of an earlier user stays in the memory of the browser.
    onSuccess: () => window.location.assign(target),
  });

  useEffect(() => {
    if (onlyElsewhere) {
      signInElsewhere(target);
    }
  }, [onlyElsewhere, target]);

  if (!options.data || onlyElsewhere) {
    return options.error ? <ErrorMessage error={options.error} /> : <p>Loading…</p>;
  }
  return (
    <Panel title="Sign in">
      <form onSubmit={onSubmit((read) => signIn.mutate({ email: read("email"), password: read("password") }))} className="space-y-4">
        <Field label="Email address" name="email" type="email" autoComplete="username" maxLength={254} required />
        <Field label="Password" name="password" type="password" autoComplete="current-password" maxLength={128} required />
        <ErrorMessage error={signIn.error} />
        <Button type="submit" className="w-full" disabled={signIn.isPending}>
          Sign in
        </Button>
      </form>
      {options.data.sso && (
        <Button variant="outline" className="w-full" onClick={() => signInElsewhere(target)}>
          Continue with single sign-on
        </Button>
      )}
      <p className="text-sm">
        <Link to="/forgotten-password" className="underline">
          Forgot your password?
        </Link>
      </p>
      <p className="text-muted-foreground text-sm">
        No account yet?{" "}
        {options.data.signUp ? (
          <Link to="/new-account" className="underline">
            Make one
          </Link>
        ) : (
          "Ask somebody who uses this app to invite you."
        )}
      </p>
    </Panel>
  );
}
