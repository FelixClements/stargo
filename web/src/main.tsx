import { QueryClientProvider } from "@tanstack/react-query";
import { createRouter, RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { report, watchErrors } from "./core/browser-errors";
import { appearance, setAppearance, takeSecret } from "./core/client";
import { queryClient } from "./core/queries";
import "./index.css";
import { routeTree } from "./routeTree.gen";

takeSecret();
setAppearance(appearance());

const router = createRouter({ routeTree, scrollRestoration: true });
watchErrors(() => router.state.matches.at(-1)?.routeId ?? "");

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }

  interface StaticDataRouteOption {
    /** Adds the page to the menu. Those of core come last, from 10000. */
    nav?: { label: string; order: number; adminOnly?: boolean; managersOnly?: boolean };
    /** The page is for people who are not signed in. */
    public?: true;
  }
}

const root = document.getElementById("root");
if (!root) {
  throw new Error("index.html has no element with id root");
}
createRoot(root, {
  // The page shows these, so the browser itself does not report them.
  onCaughtError: (error) => {
    console.error(error);
    report(error);
  },
}).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
