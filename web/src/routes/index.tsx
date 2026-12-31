import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { meQuery } from "@/core/queries";

export const Route = createFileRoute("/")({ component: HomePage });

function HomePage() {
  const { data: me } = useQuery(meQuery);
  return <h1 className="text-2xl font-semibold">Welcome, {me?.name}</h1>;
}
