/**
 * Requests.tsx
 *
 * User: Caregiver
 *
 * Video requests page at `/requests`. Staff ask, from the staff app, for a
 * video when the carepartner needs one the library doesn't have. Each open
 * request shows here, newest first: the situation (the same ones media is
 * tagged with), who they were asking for, and staff's note if they typed one.
 * The caregiver reaches out to the family, adds the video on the Photos,
 * Videos & Audio page tagged as the request suggests, and marks the request
 * done. Done requests are listed below, greyed out.
 *
 * The nav bar shows how many are open (useOpenRequestCount).
 */

import { Check, Film, Upload } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { FOCUS_RING } from "../components/ui/styles";
import { useToast } from "../components/ui/toastContext";
import { useAuth } from "../context/AuthContext";
import { friendlyError, listVideoRequests, markRequestDone, notifyRequestsChanged } from "../requests/api";
import type { VideoRequest } from "../requests/api";
import { TOPIC_LABELS } from "../requests/constants";

const PRIMARY_BUTTON = `flex items-center gap-2 h-11 px-[18px] rounded-[10px] border-2 border-accent bg-accent hover:brightness-95 text-on-accent text-base font-bold cursor-pointer disabled:opacity-50 disabled:cursor-default ${FOCUS_RING}`;
const SECONDARY_BUTTON = `flex items-center gap-2 h-11 px-[18px] rounded-[10px] border-2 border-ink-muted bg-surface hover:bg-page text-ink text-base font-bold cursor-pointer disabled:opacity-50 disabled:cursor-default ${FOCUS_RING}`;

/** "just now", "5 minutes ago", "yesterday", or a date */
function whenAsked(iso: string, now: number): string {
  const minutes = Math.round((now - Date.parse(iso)) / 60_000);
  if (minutes < 1) return "just now";
  if (minutes < 60) return `${minutes} minute${minutes === 1 ? "" : "s"} ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} hour${hours === 1 ? "" : "s"} ago`;
  if (hours < 48) return "yesterday";
  return new Date(iso).toLocaleDateString(undefined, { month: "long", day: "numeric" });
}

/** The request's heading: the situation, or who they were asking for */
function requestTitle(request: VideoRequest): string {
  if (request.topic === "asking_for_someone" && request.family_member_name) {
    return `Asking for ${request.family_member_name}`;
  }
  return TOPIC_LABELS[request.topic];
}

/** How to tag the new video so staff find it where they looked */
function tagHint(request: VideoRequest): string {
  switch (request.topic) {
    case "asking_for_someone":
      return request.family_member_name
        ? `When you add the video, tag it with ${request.family_member_name} so staff find it under their name.`
        : "When you add the video, tag it with the person it's about so staff find it under their name.";
    case "something_else":
      return "When you add the video, tag it with the situation that fits best so staff can find it.";
    default:
      return `When you add the video, tag it "${TOPIC_LABELS[request.topic]}" so staff find it there.`;
  }
}

type LoadState =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ready"; requests: VideoRequest[] };

export default function Requests() {
  // RequireCarePartner only renders this page once a carepartner is chosen
  const { user, activeCarePartnerId } = useAuth();
  const carepartnerId = activeCarePartnerId as number;
  const carepartnerName = user?.carepartners?.find((cp) => cp.id === carepartnerId)?.name ?? "Your carepartner";
  const firstName = carepartnerName.split(/\s+/)[0];

  const toast = useToast();
  const [state, setState] = useState<LoadState>({ status: "loading" });
  const [markingId, setMarkingId] = useState<number | null>(null);

  const load = useCallback(() => {
    setState({ status: "loading" });
    listVideoRequests(carepartnerId)
      .then((requests) => {
        setState({ status: "ready", requests });
        // Opening the page counts as checking, so the nav bar's count catches up
        notifyRequestsChanged();
      })
      .catch((err) => setState({ status: "error", message: friendlyError(err) }));
  }, [carepartnerId]);

  useEffect(load, [load]);

  const markDone = async (request: VideoRequest) => {
    setMarkingId(request.id);
    try {
      const updated = await markRequestDone(carepartnerId, request.id);
      setState((s) =>
        s.status === "ready"
          ? { status: "ready", requests: [...s.requests.filter((r) => r.id !== updated.id && !r.done_at), updated, ...s.requests.filter((r) => r.id !== updated.id && r.done_at)] }
          : s,
      );
      toast.show(`Marked done: ${requestTitle(request)}`);
    } catch (err) {
      toast.show(friendlyError(err));
    } finally {
      setMarkingId(null);
    }
  };

  const now = Date.now();
  const open = state.status === "ready" ? state.requests.filter((r) => !r.done_at) : [];
  const done = state.status === "ready" ? state.requests.filter((r) => r.done_at) : [];

  return (
    <div className="flex flex-col gap-4 px-7 py-5 max-w-4xl">
      <div>
        <h1 className="m-0 min-h-11 flex items-center text-3xl font-extrabold">Video requests</h1>
        <p className="mt-1 text-base text-ink-muted">
          When staff can&apos;t find a video that helps {firstName}, they can ask you for one. Reach out to the family,
          add the video under Photos, Videos &amp; Audio, then mark the request done.
        </p>
      </div>

      {state.status === "loading" && <p className="text-base text-ink-muted">Loading…</p>}

      {state.status === "error" && (
        <div role="alert" className="flex items-center gap-4 rounded-xl bg-status-red-bg text-status-red-text p-4">
          <span className="grow">{state.message}</span>
          <button type="button" className={SECONDARY_BUTTON} onClick={load}>
            Try again
          </button>
        </div>
      )}

      {state.status === "ready" && open.length === 0 && (
        <div className="flex items-center gap-3 rounded-xl bg-status-green-bg text-status-green-text p-4 text-base">
          <Check size={22} aria-hidden="true" className="shrink-0" />
          No requests waiting. Staff haven&apos;t asked for any new videos.
        </div>
      )}

      {open.length > 0 && (
        <ul className="flex flex-col gap-3 list-none m-0 p-0" aria-label="Waiting for a video">
          {open.map((request) => (
            <li key={request.id} className="flex flex-col gap-3 rounded-xl border-2 border-border bg-surface p-4">
              <div className="flex items-start gap-3">
                <Film size={26} aria-hidden="true" className="shrink-0 mt-0.5 text-accent" />
                <div className="grow min-w-0">
                  <p className="m-0 text-lg font-bold">{requestTitle(request)}</p>
                  <p className="m-0 mt-1 text-base text-ink-muted">
                    Staff asked for a short video for {carepartnerName} {whenAsked(request.created_at, now)}
                  </p>
                  {request.message && (
                    <blockquote className="m-0 mt-2 border-l-4 border-accent pl-3 text-base whitespace-pre-wrap break-words">
                      {request.message}
                    </blockquote>
                  )}
                  <p className="m-0 mt-2 text-base text-ink-muted">{tagHint(request)}</p>
                </div>
              </div>
              <div className="flex flex-wrap gap-2">
                <Link to="/media" className={PRIMARY_BUTTON}>
                  <Upload size={20} aria-hidden="true" />
                  Add a video
                </Link>
                <button
                  type="button"
                  className={SECONDARY_BUTTON}
                  disabled={markingId === request.id}
                  onClick={() => markDone(request)}
                >
                  <Check size={20} aria-hidden="true" />
                  {markingId === request.id ? "Marking done…" : "Mark done"}
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {done.length > 0 && (
        <section aria-labelledby="done-requests" className="flex flex-col gap-2 mt-2">
          <h2 id="done-requests" className="m-0 text-xl font-bold">
            Done
          </h2>
          <ul className="flex flex-col gap-2 list-none m-0 p-0">
            {done.map((request) => (
              <li key={request.id} className="flex items-center gap-3 rounded-xl bg-status-gray-bg text-status-gray-text px-4 py-3 text-base">
                <Check size={20} aria-hidden="true" className="shrink-0" />
                <span className="grow min-w-0 truncate">
                  {requestTitle(request)}
                  {request.message && ` · "${request.message}"`}
                </span>
                <span className="shrink-0">Done {whenAsked(request.done_at as string, now)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
