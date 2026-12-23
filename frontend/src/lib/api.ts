import { ADMIN_UNAUTHORIZED_EVENT, clearAdminToken } from "@/lib/auth";

export async function api<T>(path: string, key: string, init?: RequestInit): Promise<T> {
  const headers: HeadersInit = { ...(init?.headers ?? {}) };
  if (key) (headers as Record<string, string>)["Authorization"] = `Bearer ${key}`;
  if (init?.body) (headers as Record<string, string>)["Content-Type"] = "application/json";
  const res = await fetch(path, { ...init, headers });
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  let data: { error?: { message?: string } } | T | null = null;
  try {
    data = text ? (JSON.parse(text) as { error?: { message?: string } } | T) : null;
  } catch {
    data = null;
  }
  if (!res.ok) {
    if (res.status === 401 && path.startsWith("/admin/") && !path.startsWith("/admin/auth/login")) {
      clearAdminToken();
      if (typeof window !== "undefined") {
        window.dispatchEvent(new Event(ADMIN_UNAUTHORIZED_EVENT));
      }
    }
    const message =
      data && typeof data === "object" && "error" in data && data.error?.message
        ? data.error.message
        : `${res.status} ${res.statusText}`;
    throw new Error(message);
  }
  return data as T;
}
