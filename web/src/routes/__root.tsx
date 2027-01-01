import { createRootRoute, Link, useMatches } from "@tanstack/react-router";
import { ErrorMessage } from "@/core/error-message";
import { Layout } from "@/core/layout";
import { Title } from "@/core/section";
import { PublicLayout } from "@/core/sign-in/public-layout";

export const Route = createRootRoute({
  component: Root,
  notFoundComponent: () => (
    <>
      <Title name="This page does not exist" />
      <Link to="/" className="underline">
        Go to the start
      </Link>
    </>
  ),
  errorComponent: ({ error }) => (
    <ErrorMessage error={error instanceof Error ? error : new Error("Something went wrong.")} />
  ),
});

function Root() {
  const isPublic = useMatches({ select: (matches) => matches.some(({ staticData }) => staticData.public) });
  return isPublic ? <PublicLayout /> : <Layout />;
}
