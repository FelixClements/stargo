import { useQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { api, linkToken, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";
import { useChange } from "@/core/queries";
import { Section } from "@/core/section";
import { newPassword } from "./new-password";
import { Proven } from "./proof";

/** Where the link goes that confirms another address. Only the person who asked for it can use it. */
export function NewAddressPage() {
  const token = linkToken();
  const link = useQuery({
    queryKey: ["new-address", token],
    queryFn: () => unwrap(api.POST("/api/v1/account/address/link", { body: { token } })),
    staleTime: Number.POSITIVE_INFINITY,
    enabled: token !== "",
  });
  const confirm = useChange(async (password?: string) => {
    await unwrap(api.PUT("/api/v1/account/address", { body: { token, password } }));
    window.location.assign("/account");
  });
  if (!token) {
    return (
      <Section title="Open the link again">
        <p>For your safety, this page works only when you come from the link in your email. You are signed in now, so open that link again.</p>
      </Section>
    );
  }
  if (!link.data) {
    return link.error ? <ErrorMessage error={link.error} /> : <p>Loading…</p>;
  }
  return (
    <Proven>
      <Section title={link.data.needsPassword ? "Choose a password" : "Confirm your new address"}>
        <form onSubmit={onSubmit((read) => confirm.mutate(link.data.needsPassword ? read("password") : undefined))} className="space-y-4">
          <p className="wrap-anywhere">
            From now on, you sign in with <strong>{link.data.email}</strong>
            {link.data.needsPassword ? " and this password, or with single sign-on." : " and the password that you have."}
          </p>
          {link.data.needsPassword && <Field label="Password" {...newPassword} />}
          <ErrorMessage error={confirm.error} />
          <Button type="submit" disabled={confirm.isPending}>
            {link.data.needsPassword ? "Save password" : "Use this address"}
          </Button>
        </form>
      </Section>
    </Proven>
  );
}
