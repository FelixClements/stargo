import { createFileRoute } from "@tanstack/react-router";
import { inAddress } from "@/core/table";
import { ItemsPage } from "@/features/items/items-page";
import type { ItemsAddress } from "@/features/items/queries";

const start: ItemsAddress = { search: "", page: 1, sort: "createdAt", direction: "desc" };

export const Route = createFileRoute("/t/$teamId/items/")({
  ...inAddress(start, ["name", "author", "createdAt"]),
  component: () => <ItemsPage address={Route.useSearch()} />,
  staticData: { nav: { label: "Items", order: 10 } },
});
