/**
 * api.ts
 *
 * User: Caregiver
 *
 * Calls to the video request endpoints (docs/api/screen-and-media.md, "Video
 * requests"). Staff ask the caregiver, from the staff app, for a video about
 * something the carepartner keeps asking about; the caregiver sees open
 * requests on the Video requests page and a count beside it in the nav bar.
 *
 * Errors from the server are thrown as ApiError with the server's stable
 * `code`; friendlyError turns any thrown value into wording for the caregiver.
 *
 * Anything that changes the requests calls notifyRequestsChanged, so the nav
 * bar's count updates without waiting for its next check.
 */

import { ApiError } from "../media/api";
import { ERROR_MESSAGES, GENERIC_ERROR } from "./constants";
import type { VideoTopic } from "./constants";

const API_URL = import.meta.env.VITE_API_URL;

export type { VideoTopic };

export interface VideoRequest {
  id: number;
  carepartner_id: number;
  topic: VideoTopic;
  /** With asking_for_someone, who they are asking for; null if staff didn't say (or since deleted) */
  family_member_id: number | null;
  family_member_name: string | null;
  /** What staff typed; null if nothing */
  message: string | null;
  /** RFC 3339 */
  created_at: string;
  /** RFC 3339; null while it still needs a video */
  done_at: string | null;
}

/* ============================
   Fetch helper
============================ */

// Requests change whenever staff ask or the caregiver marks one done, so never reuse a stored response
const NO_CACHE: RequestInit = { cache: "no-store" };

async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body) headers.set("Content-Type", "application/json");

  let res: Response;
  try {
    res = await fetch(`${API_URL}${path}`, { ...init, headers });
  } catch (err) {
    console.error(`${init.method ?? "GET"} ${path} could not reach the server`, err);
    throw new ApiError(0, "NETWORK_ERROR", "could not reach the server");
  }
  if (res.status === 204) return undefined as T;

  const body = await res.json().catch(() => null);
  if (!res.ok) {
    // No body to read gets the generic wording; nothing here uploads, so there is no 413 to name
    const code = body?.code ?? "INTERNAL_ERROR";
    if (!ERROR_MESSAGES[code]) console.error(`${init.method ?? "GET"} ${path} failed`, res.status, body);
    throw new ApiError(res.status, code, body?.error ?? res.statusText);
  }
  // A 200 that isn't JSON means we reached something other than the API (e.g. the web app's catch-all page)
  if (body === null) throw new ApiError(res.status, "INTERNAL_ERROR", "response was not JSON");
  return body as T;
}

/**
 * Wording to show the caregiver for anything thrown by a call here. Unknown
 * codes and anything that isn't an ApiError get the generic message.
 */
export function friendlyError(err: unknown): string {
  if (err instanceof ApiError) return ERROR_MESSAGES[err.code] ?? GENERIC_ERROR;
  return GENERIC_ERROR;
}

/* ============================
   Video requests
============================ */

/** A carepartner's requests: open ones first, newest first */
export function listVideoRequests(carepartnerId: number, status: "open" | "all" = "all"): Promise<VideoRequest[]> {
  return api<VideoRequest[]>(`/video-requests?carepartner_id=${carepartnerId}&status=${status}`, NO_CACHE);
}

/** Marks a request handled */
export async function markRequestDone(carepartnerId: number, id: number): Promise<VideoRequest> {
  const updated = await api<VideoRequest>(`/video-requests/${id}/done`, {
    method: "POST",
    body: JSON.stringify({ carepartner_id: carepartnerId }),
  });
  notifyRequestsChanged();
  return updated;
}

const CHANGED_EVENT = "dawn:video-requests-changed";

export function notifyRequestsChanged() {
  window.dispatchEvent(new Event(CHANGED_EVENT));
}

/** Calls listener whenever this tab changes the requests; returns the unsubscribe */
export function onRequestsChanged(listener: () => void): () => void {
  window.addEventListener(CHANGED_EVENT, listener);
  return () => window.removeEventListener(CHANGED_EVENT, listener);
}
