import { createFileRoute } from "@tanstack/react-router";
import { UsersPage } from "@/core/admin/users-page";
import { inAddress } from "@/core/table";

export const Route = createFileRoute("/users/")({
  ...inAddress({ search: "", page: 1 }),
  component: () => <UsersPage address={Route.useSearch()} />,
  staticData: { nav: { label: "Users", order: 10020, adminOnly: true } },
});
