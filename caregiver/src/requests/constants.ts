/**
 * constants.ts
 *
 * User: Caregiver
 *
 * Wording for the Video requests page: the topics staff can ask about, and
 * caregiver-facing messages for the server's error codes.
 */

import { SITUATIONS } from "../media/constants";
import type { Situation } from "../media/constants";

/**
 * Topics staff can ask about: the situations media is tagged with, plus
 * asking for someone and something else (Topics in
 * server/internal/models/video_requests)
 */
export type VideoTopic = Situation | "asking_for_someone" | "something_else";

/** Topic labels, in the media page's and staff app's wording */
export const TOPIC_LABELS: Record<VideoTopic, string> = {
  ...(Object.fromEntries(SITUATIONS.map((s) => [s.value, s.label])) as Record<Situation, string>),
  asking_for_someone: "Asking for someone",
  something_else: "Something else",
};

export const GENERIC_ERROR = "Something went wrong. Please try again.";

// Caregiver-facing wording for the server's error codes (docs/api/screen-and-media.md), plus NETWORK_ERROR
export const ERROR_MESSAGES: Record<string, string> = {
  INVALID_REQUEST: GENERIC_ERROR,
  INTERNAL_ERROR: GENERIC_ERROR,
  // Not a server code: the request never got an answer
  NETWORK_ERROR: "Can't reach the server. Check your connection and try again.",
  NOT_FOUND: "This request was removed. Refresh to see the latest.",
};
