import { createFileRoute } from "@tanstack/react-router";
import { LinkPage } from "@/core/sign-in/link-page";

export const Route = createFileRoute("/link")({
  component: LinkPage,
  staticData: { public: true },
});
