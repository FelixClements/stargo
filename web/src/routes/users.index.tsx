import { createFileRoute } from "@tanstack/react-router";
import { UsersPage } from "@/core/admin/users-page";

export const Route = createFileRoute("/users/")({
  component: UsersPage,
  staticData: { nav: { label: "Users", order: 200, adminOnly: true } },
});
