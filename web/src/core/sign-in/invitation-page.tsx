import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { ApiError, api, forgetInvitation, invitationToken, signIn, signOut, unwrap } from "@/core/client";
import { ErrorMessage, Waiting } from "@/core/error-message";
import { signInQuery } from "@/core/queries";
import { roleNames } from "@/core/team/roles";
import { OpenLinkAgain, PasswordForm } from "./link-page";
import { Panel } from "./public-layout";

/** Where the link of an invitation goes, also after signing in for it. */
export function InvitationPage() {
  const [token] = useState(invitationToken);
  const options = useQuery(signInQuery);
  const invitation = useQuery({
    queryKey: ["invitation", token],
    queryFn: () => unwrap(api.POST("/api/v1/invitation", { body: { token } })),
    staleTime: "static",
    enabled: token !== "",
  });
  const accept = useMutation({
    mutationFn: () => unwrap(api.POST("/api/v1/invitation/accept", { body: { token } })),
    onSuccess: ({ teamId }) => {
      forgetInvitation();
      window.location.assign(`/t/${teamId}`);
    },
  });
  const leave = useMutation({ mutationFn: signOut, onSuccess: () => invitation.refetch() });

  // Withdrawn, used or too old: then there is no reason to keep the secret.
  const isGone = [invitation.error, accept.error].some((error) => error instanceof ApiError && error.problem.code === "invitation_gone");
  useEffect(() => {
    if (isGone) {
      forgetInvitation();
    }
  }, [isGone]);

  if (!token) {
    return <OpenLinkAgain />;
  }
  if (!invitation.data || !options.data) {
    const waiting = invitation.data ? options : invitation;
    return (
      <Panel title={waiting.error ? "This does not work" : "One moment"}>
        <Waiting on={waiting} />
        <a href="/" className="text-sm underline">
          Go to the app
        </a>
      </Panel>
    );
  }
  const { team, invitedBy, role, email, hasAccount, signedInAs } = invitation.data;
  return (
    <Panel title={`Join ${team}`}>
      <p className="wrap-anywhere">
        {invitedBy} invites {email} to the team {team}, as {roleNames[role].toLowerCase()}.
      </p>
      {signedInAs && (
        <>
          <ErrorMessage error={accept.error ?? leave.error} />
          <Button className="w-full" disabled={accept.isPending} onClick={() => accept.mutate()}>
            Join the team
          </Button>
          <p className="text-muted-foreground text-sm wrap-anywhere">You are signed in as {signedInAs}.</p>
          <Button variant="outline" size="sm" disabled={leave.isPending} onClick={() => leave.mutate()}>
            Sign out
          </Button>
        </>
      )}
      {!signedInAs && options.data.email && !hasAccount && (
        <PasswordForm
          email={email}
          withName
          button="Make account and join"
          save={async (choice) => {
            await unwrap(api.POST("/api/v1/invitation/new-account", { body: { token, ...choice } }));
            forgetInvitation();
          }}
        />
      )}
      {!signedInAs && (hasAccount || options.data.sso) && (
        <Button variant={hasAccount || !options.data.email ? "default" : "outline"} className="w-full" onClick={signIn}>
          {options.data.email && !hasAccount ? "I already have an account" : "Sign in to join"}
        </Button>
      )}
    </Panel>
  );
}
