import { Routes, Route } from "react-router-dom";
import Home from "./pages/Home";
import Calendar from "./pages/Calendar";
import Media from "./pages/Media";
import Family from "./pages/Family";
import Requests from "./pages/Requests";
import Preview from "./pages/Preview";
import Login from "./pages/Login";
import Settings from "./pages/Settings";
import AccountSetupPage from "./pages/AccountSetup";
import SelectCarepartner from "./pages/SelectCarepartner";
import RequireLogin from "./components/RequireLogin";
import RequireCarePartner from "./components/RequireCarepartner";
import AppShell from "./components/AppShell";
import ToastLayout from "./components/ToastLayout";

function App() {
  return (
    <Routes>
      {/* The only page open to someone who isn't logged in */}
      <Route element={<ToastLayout />}>
        <Route path="/login" element={<Login />} />
      </Route>

      {/* Everything else needs a login; RequireLogin sends anyone else to /login */}
      <Route element={<RequireLogin />}>
      {/* Pages with the left nav bar */}
      <Route
        element={
          <RequireCarePartner>
            <AppShell />
          </RequireCarePartner>
        }
      >
        <Route path="/" element={<Home />} />
        <Route path="/calendar" element={<Calendar />} />
        <Route path="/media" element={<Media />} />
        <Route path="/requests" element={<Requests />} />
        {/* Future implementation: reachable by URL only, not linked in the nav bar */}
        <Route path="/family" element={<Family />} />
      </Route>

      {/* Pages without the nav bar; ToastLayout gives them a toast viewport */}
      <Route element={<ToastLayout />}>
        {/* Full screen, no nav bar; opened by the home page's Full screen button */}
        <Route
          path="/preview"
          element={
            <RequireCarePartner>
              <Preview />
            </RequireCarePartner>
          }
        />

        <Route path="/settings" element={<Settings />} />
        <Route path="/setup" element={<AccountSetupPage />} />
        <Route path="/select-carepartner" element={<SelectCarepartner />} />
      </Route>
      </Route>
    </Routes>
  );
}

export default App;
