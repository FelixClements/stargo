import { createFileRoute } from "@tanstack/react-router";
import { ItemPage } from "@/features/items/item-page";

export const Route = createFileRoute("/t/$teamId/items/$itemId")({ component: () => <ItemPage id={Route.useParams().itemId} /> });
