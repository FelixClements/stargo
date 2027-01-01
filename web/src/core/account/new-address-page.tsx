import { useQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { api, linkToken, unwrap } from "@/core/client";
import { ErrorMessage, Waiting } from "@/core/error-message";
import { useChange } from "@/core/queries";
import { Section, Title } from "@/core/section";
import { Proven } from "./proof";

/** Where the link goes that confirms another address. Only the person who asked for it can use it. */
export function NewAddressPage() {
  const token = linkToken();
  const link = useQuery({
    queryKey: ["new-address", token],
    queryFn: () => unwrap(api.POST("/api/v1/account/address/link", { body: { token } })),
    staleTime: "static",
    enabled: token !== "",
  });
  const confirm = useChange(async () => {
    await unwrap(api.PUT("/api/v1/account/address", { body: { token } }));
    window.location.assign("/account");
  });
  return (
    <>
      <Title name="Your new address" />
      {!token && (
        <p>For your safety, this page works only when you come from the link in your email. You are signed in now, so open that link again.</p>
      )}
      {token && !link.data && <Waiting on={link} />}
      {link.data && (
        <Proven>
          <Section title="Use this address">
            <p className="wrap-anywhere">
              From now on, you sign in with <strong>{link.data.email}</strong> and the password that you have.
            </p>
            <ErrorMessage error={confirm.error} />
            <Button disabled={confirm.isPending} onClick={() => confirm.mutate()}>
              Use this address
            </Button>
          </Section>
        </Proven>
      )}
    </>
  );
}
