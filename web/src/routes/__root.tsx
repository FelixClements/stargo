import { createRootRoute, useMatches } from "@tanstack/react-router";
import { ErrorMessage } from "@/core/error-message";
import { Layout } from "@/core/layout";
import { PublicLayout } from "@/core/sign-in/public-layout";

export const Route = createRootRoute({
  component: Root,
  notFoundComponent: () => <p>This page does not exist.</p>,
  errorComponent: ({ error }) => (
    <ErrorMessage error={error instanceof Error ? error : new Error("Something went wrong.")} />
  ),
});

function Root() {
  const isPublic = useMatches({ select: (matches) => matches.some(({ staticData }) => staticData.public) });
  return isPublic ? <PublicLayout /> : <Layout />;
}
