import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect } from "react";
import { Button } from "@/components/ui/button";
import { api, safePath, signInElsewhere, unwrap } from "@/core/client";
import { Waiting } from "@/core/error-message";
import { Field, Form } from "@/core/form";
import { signInQuery } from "@/core/queries";
import { Panel } from "./public-layout";

export function SignInPage({ next }: { next: string }) {
  const options = useQuery(signInQuery);
  const target = safePath(next);
  const onlyElsewhere = options.data?.email === false;

  useEffect(() => {
    if (onlyElsewhere) {
      signInElsewhere(target);
    }
  }, [onlyElsewhere, target]);

  if (!options.data || onlyElsewhere) {
    return <Waiting on={options} />;
  }
  return (
    <Panel title="Sign in">
      <Form
        button="Sign in"
        send={async (read) => {
          await unwrap(api.POST("/api/v1/sign-in/password", { body: { email: read("email"), password: read("password") } }));
          // Loads the page again, so nothing of an earlier user stays in the memory of the browser.
          window.location.assign(target);
        }}
      >
        <Field label="Email address" name="email" type="email" autoComplete="username" maxLength={254} required />
        <Field label="Password" name="password" type="password" autoComplete="current-password" maxLength={128} required />
      </Form>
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
