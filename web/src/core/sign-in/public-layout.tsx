import { Outlet } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Card, CardContent, CardHeader } from "@/components/ui/card";

/** For pages that work without signing in. */
export function PublicLayout() {
  return (
    <main className="mx-auto max-w-md space-y-6 p-4 sm:pt-16">
      <p className="text-center font-semibold">myapp</p>
      <Outlet />
    </main>
  );
}

/** One question with its title. */
export function Panel({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card>
      <CardHeader>
        <h1 className="text-xl font-semibold">{title}</h1>
      </CardHeader>
      <CardContent className="space-y-4 [&_button]:w-full">{children}</CardContent>
    </Card>
  );
}
