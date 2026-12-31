import { createFileRoute } from "@tanstack/react-router";
import { ForgottenPasswordPage } from "@/core/sign-in/email-pages";

export const Route = createFileRoute("/forgotten-password")({
  component: ForgottenPasswordPage,
  staticData: { public: true },
});
