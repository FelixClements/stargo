import { createRootRoute } from "@tanstack/react-router";
import { ErrorMessage } from "@/core/error-message";
import { Layout } from "@/core/layout";

export const Route = createRootRoute({
  component: Layout,
  notFoundComponent: () => <p>This page does not exist.</p>,
  errorComponent: ({ error }) => (
    <ErrorMessage error={error instanceof Error ? error : new Error("Something went wrong.")} />
  ),
});
