/**
 * useOpenRequestCount.ts
 *
 * User: Caregiver
 *
 * How many video requests from staff are waiting on the caregiver, for the nav
 * bar's notification count. Checks when the page loads, every minute while the
 * tab is visible, when the caregiver comes back to the tab, and right after
 * this tab marks one done. Null until the first check succeeds; a failed check
 * keeps the last count rather than showing an error in the nav bar.
 */

import { useEffect, useState } from "react";
import { listVideoRequests, onRequestsChanged } from "./api";

const CHECK_EVERY_MS = 60_000;

export function useOpenRequestCount(carepartnerId: number | null): number | null {
  const [count, setCount] = useState<number | null>(null);

  useEffect(() => {
    setCount(null);
    if (!carepartnerId) return;

    let cancelled = false;
    const check = () => {
      if (document.visibilityState === "hidden") return;
      listVideoRequests(carepartnerId, "open")
        .then((open) => {
          if (!cancelled) setCount(open.length);
        })
        .catch(() => {
          // Keep the last count; the Video requests page shows errors
        });
    };

    check();
    const timer = window.setInterval(check, CHECK_EVERY_MS);
    document.addEventListener("visibilitychange", check);
    const unsubscribe = onRequestsChanged(check);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", check);
      unsubscribe();
    };
  }, [carepartnerId]);

  return count;
}
