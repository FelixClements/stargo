import { QueryCache, MutationCache, QueryClient, queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, api, signIn, unwrap } from "./client";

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
  staleTime: Number.POSITIVE_INFINITY,
});

/** The signed-in user. */
export const meQuery = queryOptions({
  queryKey: ["me"],
  queryFn: () => unwrap(api.GET("/api/v1/me")),
  staleTime: 60_000,
});

/** The page of the own account, also for how long this sign-in counts as recent. */
export const accountQuery = queryOptions({
  queryKey: ["account"],
  queryFn: () => unwrap(api.GET("/api/v1/account")),
});

/** Changes something, and then shows how everything is now. Also after an error: maybe somebody else changed it. */
export function useChange<T = void>(change: (value: T) => Promise<unknown>) {
  const client = useQueryClient();
  return useMutation({ mutationFn: change, onSettled: () => client.invalidateQueries() });
}
