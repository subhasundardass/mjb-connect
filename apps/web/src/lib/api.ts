const API_BASE = "/api";

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(`${API_BASE}${path}`, {
    ...init,
    credentials: "include",
    headers: {
      ...(init.body ? { "Content-Type": "application/json" } : {}),
      ...init.headers,
    },
  });
  const data = response.status === 204 ? null : await response.json().catch(() => null);
  if (!response.ok) {
    throw new ApiError(response.status, data?.error ?? data?.message ?? "Request failed");
  }
  return data as T;
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  post: <T>(path: string, body?: unknown, headers?: HeadersInit) =>
    request<T>(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body), headers }),
  patch: <T>(path: string, body: unknown) =>
    request<T>(path, { method: "PATCH", body: JSON.stringify(body) }),
  put: <T>(path: string, body: unknown) =>
    request<T>(path, { method: "PUT", body: JSON.stringify(body) }),
  delete: <T>(path: string) => request<T>(path, { method: "DELETE" }),
};

export type User = { id: number; organization_id: number; name: string; email: string; status?: string };
export type Conversation = {
  id: number; account_id: number; account_name: string; chat_id: string; title: string;
  group_id?: number | null; contact_id?: number | null; assigned_user_id?: number | null;
  assigned_user_name?: string; department_id?: number | null; department_name?: string;
  status: "open" | "archived"; unread_count: number; last_message_body: string;
  last_message_direction: string; last_message_at?: string; updated_at: string;
};
export type Message = {
  id: number; account_id: number; chat_id: string; sender_jid?: string; sender_name?: string;
  direction: "inbound" | "outbound"; type: string; body: string; status: string; sent_at: string;
  error_message?: string;
};
export type Contact = {
  id: number; display_name: string; phone_e164?: string; email?: string;
  company_name?: string; status: string; notes?: string;
};
export type ChatGroup = {
  id: number; subject: string; external_id: string; status: string;
  category_id?: number | null; category_name?: string; account_name?: string; member_count?: number;
};
export type WhatsAppAccount = {
  id: number; name: string; provider: string; phone_number?: string; status: string;
  last_connected_at?: string;
};
