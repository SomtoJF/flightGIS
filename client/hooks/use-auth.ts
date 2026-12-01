"use client";

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { AuthError, getCurrentUser, logout } from "@/lib/auth";

const currentUserQuery = queryOptions({
  queryKey: ["auth", "current-user"],
  queryFn: ({ signal }) => getCurrentUser(signal),
  retry: (failureCount, error) =>
    failureCount < 1 && (!(error instanceof AuthError) || error.status >= 500),
});

export function useAuth() {
  const queryClient = useQueryClient();
  const current = useQuery({
    ...currentUserQuery,
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
  });
  const signOut = useMutation({
    mutationFn: logout,
    onSuccess: async () => {
      await queryClient.cancelQueries({ queryKey: currentUserQuery.queryKey });
      queryClient.setQueryData(currentUserQuery.queryKey, null);
    },
  });

  async function refreshSession() {
    await queryClient.cancelQueries({ queryKey: currentUserQuery.queryKey });
    const user = await queryClient.fetchQuery(currentUserQuery);
    if (!user)
      throw new Error("Could not confirm your session. Try signing in again.");
  }

  return {
    authed: Boolean(current.data),
    user: current.data,
    isPending: current.isPending,
    error: current.error,
    retry: current.refetch,
    refreshSession,
    signOut: signOut.mutate,
    isSigningOut: signOut.isPending,
    signOutError: signOut.error,
  };
}
