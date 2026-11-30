import { apiUrl } from "@/lib/api";

export type User = {
  id: string;
  username: string;
  createdAt: string;
  updatedAt: string;
};

export type Credentials = {
  username: string;
  password: string;
};

export class AuthError extends Error {
  constructor(public readonly status: number, message: string) {
    super(message);
  }
}

async function authRequest(path: string, init?: RequestInit) {
  const response = await fetch(`${apiUrl}${path}`, {
    ...init,
    credentials: "include",
    cache: "no-store",
  });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new AuthError(response.status, body?.error || "Authentication request failed");
  }
  return response;
}

export async function getCurrentUser(signal: AbortSignal): Promise<User | null> {
  try {
    const response = await authRequest("/me", { signal });
    const { data } = await response.json() as { data: User };
    return data;
  } catch (error) {
    if (error instanceof AuthError && error.status === 401) return null;
    throw error;
  }
}

export async function submitCredentials(mode: "login" | "signup", credentials: Credentials) {
  await authRequest(`/${mode}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(credentials),
  });
}

export async function logout() {
  await authRequest("/logout", { method: "POST" });
}
