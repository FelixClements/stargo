import { createFileRoute } from "@tanstack/react-router";
import { ItemsPage } from "@/features/items/items-page";

export const Route = createFileRoute("/items")({
  component: ItemsPage,
  staticData: { nav: { label: "Items", order: 10 } },
});
