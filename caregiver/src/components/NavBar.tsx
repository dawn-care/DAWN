/**
 * NavBar.tsx
 *
 * User: Caregiver
 *
 * Left navigation bar shown on every page inside AppShell.
 *
 * Responsibilities:
 *  - Show the D.A.W.N. branding
 *  - Show the active carepartner's initials avatar and name
 *  - Link to Carepartner Screen, Calendar, Photos, Videos & Audio, and Video requests,
 *    with how many video requests from staff are waiting (useOpenRequestCount)
 *  - Link to account settings, labeled with the signed-in caregiver's name, with the theme menu beside it
 *
 * /family exists as a stub route but is intentionally not linked here yet.
 */

import type { ReactNode } from "react";
import { Link, NavLink } from "react-router-dom";
import ThemeMenu from "./ThemeMenu";
import { Calendar, Film, Image, Monitor, User } from "lucide-react";
import { useAuth } from "../context/AuthContext";
import { useOpenRequestCount } from "../requests/useOpenRequestCount";

/* ============================
   Static Data
============================ */

// TODO: hardcoded until the carepartner's facility is stored.
const FACILITY = "St. Ann's";

/**
 * Nav items, in display order
 */
const NAV_ITEMS: { to: string; label: string; end?: boolean; icon: ReactNode }[] = [
  {
    to: "/",
    label: "Carepartner Screen",
    end: true, // otherwise "/" would match every route
    icon: <Monitor size={22} aria-hidden="true" className="shrink-0" />,
  },
  {
    to: "/calendar",
    label: "Calendar",
    icon: <Calendar size={22} aria-hidden="true" className="shrink-0" />,
  },
  {
    to: "/media",
    label: "Photos, Videos & Audio",
    icon: <Image size={22} aria-hidden="true" className="shrink-0" />,
  },
  {
    to: "/requests",
    label: "Video requests",
    icon: <Film size={22} aria-hidden="true" className="shrink-0" />,
  },
];

/* ============================
   Helpers
============================ */

/**
 * Builds avatar initials from a name: the first letter of up to
 * the first two words ("Jane Doe" → "JD"). Array.from keeps
 * multi-code-unit characters (e.g. emoji) whole.
 */
function getInitials(name: string): string {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => Array.from(part)[0].toUpperCase())
    .join("");
}

/* ============================
   Component
============================ */

/**
 * NavBar Component
 *
 * Displays the branding, active carepartner, page links,
 * and signed-in caregiver for the app shell.
 */
export default function NavBar() {

  /* ============================
     Context
  ============================ */

  // RequireLogin has loaded the caregiver before this renders
  const { user, activeCarePartnerId } = useAuth();

  /* ============================
     Derived Values
  ============================ */

  const carepartner = user?.carepartners?.find((cp) => cp.id === activeCarePartnerId);
  const carepartnerName = carepartner?.name ?? "";
  // Video requests from staff still waiting on the caregiver; the nav item's notification
  const openRequests = useOpenRequestCount(activeCarePartnerId);

  /* ============================
     Render
  ============================ */

  return (
    <nav
      aria-label="Main"
      className="w-1/5 min-w-[220px] max-w-[320px] shrink-0 flex flex-col gap-2.5 px-4 py-7 bg-nav text-on-nav border-r border-border"
    >
      <div className="shrink-0">
        <div className="text-2xl font-extrabold">D.A.W.N.</div>
        <div className="text-base text-on-nav/70">Caregiver</div>
      </div>

      <div className="flex items-center gap-3 mt-3.5 mb-2.5 shrink-0">
        <div
          aria-hidden="true"
          className="w-12 h-12 shrink-0 rounded-full bg-on-nav/15 text-on-nav flex items-center justify-center text-lg font-bold"
        >
          {carepartnerName ? getInitials(carepartnerName) : <User size={24} />}
        </div>
        <div className="flex flex-col min-w-0">
          <div className="text-[17px] font-bold truncate">{carepartnerName}</div>
          <div className="text-base text-on-nav/70">{FACILITY}</div>
        </div>
      </div>

      {NAV_ITEMS.map((item) => (
        <NavLink
          key={item.to}
          to={item.to}
          end={item.end}
          className={({ isActive }) =>
            `flex items-center gap-2.5 min-h-12 shrink-0 px-2.5 py-1.5 rounded-[10px] text-base leading-tight border-[1.5px] ${
              isActive
                ? "bg-on-nav/15 border-on-nav/40 font-bold"
                : "border-transparent hover:bg-on-nav/10"
            }`
          }
        >
          {item.icon}
          <span className="grow">{item.label}</span>
          {item.to === "/requests" && !!openRequests && (
            <span
              className="min-w-6 h-6 px-1.5 shrink-0 rounded-full bg-accent text-on-accent text-sm font-extrabold flex items-center justify-center"
              aria-label={`${openRequests} waiting`}
            >
              {openRequests}
            </span>
          )}
        </NavLink>
      ))}

      <div className="grow" />

      {/* Account settings, labeled with the signed-in caregiver's name */}
      <div className="flex items-center gap-1 shrink-0">
        <Link
          to="/settings"
          className="flex-1 min-w-0 flex items-center gap-2.5 h-12 px-2.5 rounded-[10px] text-base hover:bg-on-nav/10"
        >
          <User size={22} aria-hidden="true" className="shrink-0" />
          <span className="truncate">{user?.name}</span>
        </Link>
        <ThemeMenu />
      </div>
    </nav>
  );
}
