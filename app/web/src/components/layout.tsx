import { useMutation, useQuery } from "@tanstack/react-query";
import { Link, Outlet, useRouter } from "@tanstack/react-router";
import { signOut } from "@/api/client";
import { meQuery } from "@/api/queries";
import { ErrorMessage } from "@/components/error-message";
import { Button } from "@/components/ui/button";

/** Menu and page. Pages add themselves to the menu with `staticData.nav` in their route. */
export function Layout() {
  const me = useQuery(meQuery);
  const router = useRouter();
  const leave = useMutation({
    mutationFn: signOut,
    onSuccess: () => window.location.assign("/auth/login"),
  });

  if (!me.data) {
    return (
      <main className="mx-auto max-w-4xl p-4">{me.error ? <ErrorMessage error={me.error} /> : <p>Loading…</p>}</main>
    );
  }

  const pages = Object.values(router.routesById)
    .map((route) => ({ to: route.fullPath, nav: route.options.staticData?.nav }))
    .filter((page) => page.nav && (!page.nav.adminOnly || me.data.isAdmin))
    .sort((a, b) => (a.nav?.order ?? 0) - (b.nav?.order ?? 0));

  return (
    <>
      <header className="border-b">
        <div className="mx-auto flex max-w-4xl flex-wrap items-center gap-x-5 gap-y-2 p-4">
          <Link to="/" className="font-semibold">
            myapp
          </Link>
          <nav className="flex flex-1 flex-wrap gap-4 text-sm">
            {pages.map(({ to, nav }) => (
              <Link key={to} to={to} className="text-muted-foreground hover:text-foreground [&.active]:text-foreground">
                {nav?.label}
              </Link>
            ))}
          </nav>
          <span className="text-muted-foreground text-sm">{me.data.name}</span>
          <Button variant="outline" size="sm" onClick={() => leave.mutate()} disabled={leave.isPending}>
            Sign out
          </Button>
        </div>
      </header>
      <main className="mx-auto max-w-4xl space-y-6 p-4">
        <ErrorMessage error={leave.error} />
        <Outlet />
      </main>
    </>
  );
}
