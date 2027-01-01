import { useMutation, useQuery } from "@tanstack/react-query";
import { Link, Outlet, useParams, useRouter } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import { type Schemas, signOut } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { meQuery } from "@/core/queries";

/** Menu and page. Pages add themselves to the menu with `staticData.nav` in their route. */
export function Layout() {
  const me = useQuery(meQuery);
  const router = useRouter();
  const params = useParams({ strict: false });
  const leave = useMutation({
    mutationFn: signOut,
    onSuccess: () => window.location.assign("/sign-in"),
  });

  if (!me.data) {
    return (
      <main className="mx-auto max-w-4xl p-4">{me.error ? <ErrorMessage error={me.error} /> : <p>Loading…</p>}</main>
    );
  }

  const { teams, name, isAdmin } = me.data;
  const team = teams.find(({ id }) => id === params.teamId) ?? teams[0];
  const pages = Object.values(router.routesById)
    .map((route) => ({ path: route.fullPath, nav: route.options.staticData?.nav }))
    .filter(({ path, nav }) => nav && (!nav.adminOnly || isAdmin) && (!nav.managersOnly || team?.role !== "member") && (team || !path.includes("$teamId")))
    .sort((a, b) => (a.nav?.order ?? 0) - (b.nav?.order ?? 0));

  return (
    <>
      <header className="border-b">
        <div className="mx-auto flex max-w-4xl flex-wrap items-center gap-x-5 gap-y-2 p-4">
          <Link to="/" className="font-semibold">
            myapp
          </Link>
          {team && teams.length > 1 && <TeamChoice teams={teams} current={team.id} />}
          <nav className="order-last flex w-full flex-wrap gap-4 text-sm sm:order-none sm:w-auto sm:flex-1">
            {pages.map(({ path, nav }) => (
              <Link
                key={path}
                to={path.replace("$teamId", team?.id ?? "")}
                className="text-muted-foreground hover:text-foreground [&.active]:text-foreground"
              >
                {nav?.label}
              </Link>
            ))}
          </nav>
          <Link to="/account" title="Your account" className="text-muted-foreground hover:text-foreground ml-auto text-sm wrap-anywhere">
            {name}
          </Link>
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

/** Loads the page again, so nothing of the other team stays in the memory of the browser. */
function TeamChoice({ teams, current }: { teams: Schemas["MyTeam"][]; current: string }) {
  return (
    <select
      aria-label="Team"
      className="max-w-40 rounded-md border bg-transparent px-2 py-1 text-sm"
      value={current}
      onChange={(event) => window.location.assign(`/t/${event.target.value}`)}
    >
      {teams.map(({ id, name }) => (
        <option key={id} value={id}>
          {name}
        </option>
      ))}
    </select>
  );
}
