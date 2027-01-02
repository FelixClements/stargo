import { QueryClientProvider } from "@tanstack/react-query";
import { createRouter, RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { appearance, setAppearance, takeSecret } from "./core/client";
import { queryClient } from "./core/queries";
import "./index.css";
import { routeTree } from "./routeTree.gen";

takeSecret();
setAppearance(appearance());

const router = createRouter({ routeTree, scrollRestoration: true });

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
createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
