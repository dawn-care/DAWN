# Welcome to your Expo app 👋

This is an [Expo](https://expo.dev) project created with [`create-expo-app`](https://www.npmjs.com/package/create-expo-app).

## Get started

1. Install dependencies

   ```bash
   npm install
   ```

2. Start the app

   ```bash
   npx expo start
   ```

In the output, you'll find options to open the app in a

- [development build](https://docs.expo.dev/develop/development-builds/introduction/)
- [Android emulator](https://docs.expo.dev/workflow/android-studio-emulator/)
- [iOS simulator](https://docs.expo.dev/workflow/ios-simulator/)
- [Expo Go](https://expo.dev/go), a limited sandbox for trying out app development with Expo

You can start developing by editing the files inside the **app** directory. This project uses [file-based routing](https://docs.expo.dev/router/introduction).

## Project layout

- `app/` holds routes only. Every file in it becomes a screen.
- `src/` holds everything a route is made of, grouped by feature (`api/`, `clock/`, `pairing/`, `playback/`, `theme/`). Each feature's tests are in its `__tests__/` folder.
- `.maestro/` holds end-to-end flows.

## Backend address

With no setup, the app talks to a backend running on your computer at `http://localhost:8080/api`, on the web, the Android emulator and a tablet plugged in over USB.

On Android, `localhost` is the device itself, so `npm start`, `npm run android` and `npm run e2e` keep a USB tunnel (`adb reverse`) open while they run: port 8080 on every connected tablet and emulator leads to port 8080 on your computer. They also put back any other tunnel a device had, such as Expo's one for Metro, when it is unplugged and plugged in again or adb restarts. This is `scripts/adb-tunnels.mjs` at the repo root; it prints a line each time it sets a device's tunnels. Without adb (`ANDROID_HOME` unset and no `adb` on the PATH) it says so and the command runs as usual.

To use any other backend, copy `.env.example` to `.env.local` and set `EXPO_PUBLIC_API_URL`, for example your computer's address on the local network (`http://192.168.1.20:8080/api`) for a tablet that isn't plugged in, or the deployed server.

Android blocks plain `http://` connections in release builds. The build allows them automatically when the server address is `http://` (including the local defaults above) and keeps them blocked for an `https://` server, so production builds stay secure. After changing `EXPO_PUBLIC_API_URL`, rebuild the app.

## Deploying to tablets

Tablets get the app from **EAS Build** (Expo's build service) and later changes over the air from **EAS Update**, so no tablet is plugged in. Both read the server address from `eas.json` and `package.json`, never `.env.local`.

### One-time setup

Someone with the team's Expo account runs, from this folder:

```bash
npx eas-cli login
npx eas-cli init
```

`init` creates the EAS project and adds its ID to `app.json` (`extra.eas.projectId`); commit that. `app.config.ts` turns the ID into the update address, so if `init` says it can't write to a dynamic config, add `"extra": { "eas": { "projectId": "<the ID>" } }` to `app.json` by hand.

### Install the app on a tablet

```bash
npm run build:tablet
```

This builds a signed APK in the cloud (the `production` profile in `eas.json`, pointed at `https://startup-da.gccis.rit.edu/api`, on the `production` update channel). EAS creates and keeps the signing key. When it finishes it prints a link and a QR code: open it in the tablet's browser, allow installing from the browser once, install, then pair the tablet. Each build gets a higher version code, so a new APK installs over the old one and keeps the pairing.

### Update the app over the air

```bash
npm run update:tablet
```

This publishes the current JavaScript and assets to the `production` channel. Every tablet downloads it while its night screen shows and restarts into it (`src/updates/NightlyUpdate.tsx`), so a change published by day reaches the tablets that night. Nothing plays at night, so no clip is cut off.

An update only reaches a build whose native code matches it (`runtimeVersion` uses the `fingerprint` policy). After a native change, such as a new Expo module, an upgrade, or a change to `app.json` plugins or permissions, run `npm run build:tablet` again and reinstall on each tablet; updates published before that don't reach the new build.

To undo a bad update, publish the previous code again, or use `npx eas-cli update:roll-back-to-embedded --channel production` to send tablets back to the code their APK shipped with.

Local builds (`npm run android`, `npm run build:emulator`) aren't built for the `production` channel, so test updates on an EAS build. Development builds and the web build don't use updates at all.

## Testing at a different time of day

To see how the app behaves at another time, set `EXPO_PUBLIC_FAKE_TIME` in `.env.local` (for example `EXPO_PUBLIC_FAKE_TIME=2026-10-03T21:30:00`). The app's clock starts at that time and runs forward normally. Leave it unset for the real time. Code reads the time through `src/clock`, never `new Date()` directly, so this works everywhere.

## Tests

```bash
npm test        # unit and component tests (Jest + React Native Testing Library)
npm run e2e     # end-to-end flows (Maestro) against the app installed on an emulator or tablet
```

Unit tests live in a `__tests__/` folder inside each feature folder (`src/pairing/carepartnerId.ts` is covered by `src/pairing/__tests__/carepartnerId.test.ts`). Keep test files out of `app/`, where they would become routes.

The end-to-end flows in `.maestro/` need [Maestro](https://maestro.dev) installed and a build of the app on a running emulator or connected tablet:

Build first with the emulator closed, then start the emulator. Running both at once needs a lot of memory.

```bash
npm run build:emulator   # release build for an x86_64 emulator; needs JDK 17 or 21 (set JAVA_HOME)
npm run emulator         # in a second terminal; leave it running
npm run e2e:install
npm run e2e
```

`npm run emulator` starts the emulator named `Carepartner_Tablet` from a fresh boot. If yours has another name, run `AVD=<name> npm run emulator` (`emulator -list-avds` lists them). It finds the emulator under `$ANDROID_HOME`, or `~/Android/Sdk` when that isn't set.

`build:emulator` builds for the emulator's processor only. A real tablet needs `arm64-v8a`; use `npx expo run:android --variant release` with the tablet connected.

The emulator starts at Android's home screen and doesn't open the app by itself. Open it from the app drawer (swipe up, tap **carepartner**) or with `adb shell am start -n org.dawncare.carepartner/.MainActivity`. The app stays installed across emulator restarts; reinstall only after code changes.

### Known issue: emulator sound

On Linux, the emulator's sound can stop working after the first video or song: later items play (their position advances and they move on when they end) but are silent, and the emulator's log reports a stalled audio device. Restarting the emulator with `-no-snapshot-load` brings sound back for the first item only. This hasn't been seen in the browser. Check sound in the web build or on a real Android device, and use the emulator for everything else.

## Get a fresh project

When you're ready, run:

```bash
npm run reset-project
```

This command will move the starter code to the **app-example** directory and create a blank **app** directory where you can start developing.

## Learn more

To learn more about developing your project with Expo, look at the following resources:

- [Expo documentation](https://docs.expo.dev/): Learn fundamentals, or go into advanced topics with our [guides](https://docs.expo.dev/guides).
- [Learn Expo tutorial](https://docs.expo.dev/tutorial/introduction/): Follow a step-by-step tutorial where you'll create a project that runs on Android, iOS, and the web.

## Join the community

Join our community of developers creating universal apps.

- [Expo on GitHub](https://github.com/expo/expo): View our open source platform and contribute.
- [Discord community](https://chat.expo.dev): Chat with Expo users and ask questions.
