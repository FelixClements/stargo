import { createFileRoute } from "@tanstack/react-router";
import { InvitationPage } from "@/core/sign-in/invitation-page";

export const Route = createFileRoute("/invitation")({
  component: InvitationPage,
  staticData: { public: true },
});
