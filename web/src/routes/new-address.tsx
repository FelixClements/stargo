import { createFileRoute } from "@tanstack/react-router";
import { NewAddressPage } from "@/core/account/new-address-page";

export const Route = createFileRoute("/new-address")({ component: NewAddressPage });
