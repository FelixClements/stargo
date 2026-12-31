import { createFileRoute } from "@tanstack/react-router";
import { SignInPage } from "@/core/sign-in/sign-in-page";

export const Route = createFileRoute("/sign-in")({
  component: Page,
  staticData: { public: true },
  validateSearch: ({ next }: { next?: unknown }) => (typeof next === "string" ? { next } : {}),
});

function Page() {
  return <SignInPage next={Route.useSearch().next ?? "/"} />;
}
