import { createFileRoute } from "@tanstack/react-router";
import { AccountPage } from "@/core/account/account-page";

export const Route = createFileRoute("/account")({ component: AccountPage });
