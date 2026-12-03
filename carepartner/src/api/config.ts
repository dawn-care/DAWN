/**
 * The local development backend, on every platform. On Android (a tablet over
 * USB or the emulator) `localhost` reaches this computer through the USB tunnel
 * that `npm start`, `npm run android` and `npm run e2e` set up
 * (scripts/adb-tunnels.mjs at the repo root).
 */
export const LOCAL_API_URL = "http://localhost:8080/api";

// Set EXPO_PUBLIC_API_URL in .env.local to use any other backend, such as the
// computer's network address for a tablet that isn't plugged in.
export const API_URL = process.env.EXPO_PUBLIC_API_URL ?? LOCAL_API_URL;
