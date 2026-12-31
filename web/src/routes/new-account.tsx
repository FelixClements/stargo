import { createFileRoute } from "@tanstack/react-router";
import { NewAccountPage } from "@/core/sign-in/email-pages";

export const Route = createFileRoute("/new-account")({
  component: NewAccountPage,
  staticData: { public: true },
});
