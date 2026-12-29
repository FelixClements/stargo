import { createFileRoute } from "@tanstack/react-router";
import { AdminItemsPage } from "@/features/items/admin-items-page";

export const Route = createFileRoute("/admin/items")({
  component: AdminItemsPage,
  staticData: { nav: { label: "All items", order: 90, adminOnly: true } },
});
