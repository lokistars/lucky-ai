const TOKEN_KEY = "lucky_ai_admin_token";

export const ADMIN_UNAUTHORIZED_EVENT = "lucky-ai:admin-unauthorized";

export function getAdminToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_KEY);
  } catch {
    return null;
  }
}

export function setAdminToken(token: string) {
  try {
    localStorage.setItem(TOKEN_KEY, token);
  } catch {}
}

export function clearAdminToken() {
  try {
    localStorage.removeItem(TOKEN_KEY);
  } catch {}
}
