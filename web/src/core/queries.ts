import { QueryCache, MutationCache, QueryClient, queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, api, signIn, unwrap } from "./client";
import { setTimeZone } from "./format";
import { say } from "./messages";

function onError(error: Error) {
  if (error instanceof ApiError && error.problem.status === 401) {
    signIn();
  }
}

export const queryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      // Trying again helps when the server is briefly away, not when it says no.
      retry: (count, error) => count < 2 && !(error instanceof ApiError && error.problem.status < 500),
    },
  },
});

/** Which ways to sign in the app has. */
export const signInQuery = queryOptions({
  queryKey: ["sign-in"],
  queryFn: () => unwrap(api.GET("/api/v1/sign-in")),
  staleTime: "static",
});

let shown = "";

/** The signed-in user. When somebody else signed in through another tab, this one starts again. */
export const meQuery = queryOptions({
  queryKey: ["me"],
  queryFn: async () => {
    const me = await unwrap(api.GET("/api/v1/me"));
    setTimeZone(me.timeZone);
    shown ||= me.id;
    if (shown !== me.id) {
      window.location.reload();
    }
    return me;
  },
  staleTime: 60_000,
  refetchOnWindowFocus: "always",
});

/** The page of the own account, also for how long this sign-in counts as recent. */
export const accountQuery = queryOptions({
  queryKey: ["account"],
  queryFn: () => unwrap(api.GET("/api/v1/account")),
});

/**
 * Changes something, and then shows how everything is now. Also after an error: maybe somebody else changed it.
 * When it worked, `done` is shown for a few seconds.
 */
export function useChange<T = void>(change: (value: T) => Promise<unknown>, done?: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: () => done && say(done),
    onSettled: () => client.invalidateQueries(),
  });
}
