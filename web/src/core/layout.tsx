import { useMutation, useQuery } from "@tanstack/react-query";
import { Link, Outlet, useParams, useRouter } from "@tanstack/react-router";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { type Schemas, signOut } from "@/core/client";
import { ErrorMessage, Waiting } from "@/core/error-message";
import { Messages } from "@/core/messages";
import { meQuery } from "@/core/queries";

/** Menu and page. Pages add themselves to the menu with `staticData.nav` in their route. */
export function Layout() {
  const me = useQuery(meQuery);
  const router = useRouter();
  const params = useParams({ strict: false });
  const [open, setOpen] = useState(false); // only on a phone
  const leave = useMutation({
    mutationFn: signOut,
    onSuccess: () => window.location.assign("/sign-in"),
  });

  if (!me.data) {
    return (
      <main className="mx-auto max-w-4xl p-4">
        <Waiting on={me} />
      </main>
    );
  }

  const { teams, name, isAdmin } = me.data;
  const team = teams.find(({ id }) => id === params.teamId) ?? teams[0];
  const pages = Object.values(router.routesById)
    .map((route) => ({ path: route.fullPath, nav: route.options.staticData?.nav }))
    .filter(({ path, nav }) => nav && (!nav.adminOnly || isAdmin) && (!nav.managersOnly || team?.role !== "member") && (team || !path.includes("$teamId")))
    .sort((a, b) => (a.nav?.order ?? 0) - (b.nav?.order ?? 0));
  const link = "text-muted-foreground hover:text-foreground [&.active]:text-foreground [&.active]:font-medium max-sm:py-2";
  const close = () => setOpen(false);

  return (
    <>
      <a href="#page" className="bg-background sr-only p-4 underline focus:not-sr-only focus:block">
        Skip the menu
      </a>
      <header className="border-b">
        <div className="mx-auto flex max-w-4xl flex-wrap items-center gap-x-5 gap-y-2 p-4">
          <Link to="/" className="font-semibold" onClick={close}>
            myapp
          </Link>
          {team && teams.length > 1 && <TeamChoice teams={teams} current={team.id} />}
          <Button variant="outline" size="sm" className="ml-auto sm:hidden" aria-expanded={open} aria-controls="menu" onClick={() => setOpen(!open)}>
            Menu
          </Button>
          <div id="menu" className={`${open ? "flex" : "hidden"} w-full flex-col gap-x-5 text-sm sm:flex sm:w-auto sm:flex-1 sm:flex-row sm:items-center`}>
            <nav aria-label="Pages of the app" className="flex flex-col gap-x-4 sm:flex-1 sm:flex-row sm:flex-wrap">
              {pages.map(({ path, nav }) => (
                <Link key={path} to={path.replace("$teamId", team?.id ?? "")} className={link} onClick={close}>
                  {nav?.label}
                </Link>
              ))}
            </nav>
            <Link to="/account" title="Your account" className={`${link} wrap-anywhere max-sm:border-t`} onClick={close}>
              {name}
            </Link>
            <Button variant="outline" size="sm" className="max-sm:mt-2" onClick={() => leave.mutate()} disabled={leave.isPending}>
              Sign out
            </Button>
          </div>
        </div>
      </header>
      <main id="page" tabIndex={-1} className="mx-auto max-w-4xl space-y-6 p-4 outline-none">
        <ErrorMessage error={leave.error} />
        <Outlet />
      </main>
      <Messages />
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
