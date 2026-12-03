#!/usr/bin/env node
/**
 * adb-tunnels.mjs
 *
 * Runs a command (such as `expo start`) and, while it runs, keeps USB tunnels
 * (`adb reverse`) on every connected Android device and emulator, so the apps
 * reach this computer at `localhost`:
 *
 *   - SERVER_PORT, the Go server, which the Android apps call at
 *     http://localhost:8080/api by default (carepartner/src/api/config.ts,
 *     staff/lib/config.ts).
 *   - Any other tunnel already set up on a device, such as the one Expo makes
 *     for Metro. adb forgets every tunnel when a device is unplugged or adb
 *     restarts; this puts them back when the device returns.
 *
 * Usage, from an app's package.json:  node ../scripts/adb-tunnels.mjs expo start
 *
 * Without adb (web-only development, CI) it says so once and just runs the
 * command. It exits with the command's exit code.
 */

import { spawn, spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

/** The Go server's port in development (PORT in server/cmd/main.go). */
export const SERVER_PORT = 8080;

/** How often to note the tunnels on each device, so they can be put back. */
const REMEMBER_EVERY_MS = 5_000;

/** How long to wait before watching again after adb's server stops. */
const RETRY_MS = 2_000;

const LOG_PREFIX = "[adb-tunnels]";

/**
 * Where adb is: the Android SDK's copy if ANDROID_HOME or ANDROID_SDK_ROOT
 * points at one, otherwise plain `adb` from the PATH.
 */
export function findAdb(env = process.env, exists = existsSync, platform = process.platform) {
  const name = platform === "win32" ? "adb.exe" : "adb";
  for (const sdk of [env.ANDROID_HOME, env.ANDROID_SDK_ROOT]) {
    if (!sdk) continue;
    const candidate = path.join(sdk, "platform-tools", name);
    if (exists(candidate)) return candidate;
  }
  return "adb";
}

/**
 * Reads what `adb track-devices` has sent so far. Each message is a 4-digit hex
 * length followed by that many characters: one "serial\tstate" line per device.
 * Returns the latest complete device list (null if no message is complete yet)
 * and whatever is left over.
 */
export function readTrackDevices(buffer) {
  let rest = buffer;
  let latest = null;
  while (rest.length >= 4) {
    const length = Number.parseInt(rest.slice(0, 4), 16);
    if (Number.isNaN(length) || rest.length < 4 + length) break;
    const body = rest.slice(4, 4 + length);
    rest = rest.slice(4 + length);
    latest = body
      .split("\n")
      .map((line) => line.trim().split(/\s+/))
      .filter(([serial, state]) => serial && state)
      .map(([serial, state]) => ({ serial, state }));
  }
  return { devices: latest, rest };
}

/**
 * The tunnels in `adb reverse --list` output, as "remote local" pairs such as
 * "tcp:8082 tcp:8082". Each line starts with the connection type ("UsbFfs",
 * "host-17"), which isn't needed to set the tunnel again.
 */
export function readReverseList(text) {
  return text
    .split("\n")
    .map((line) => line.trim().split(/\s+/))
    .filter((parts) => parts.length >= 3 && parts[1].startsWith("tcp:") && parts[2].startsWith("tcp:"))
    .map((parts) => `${parts[1]} ${parts[2]}`);
}

/** The server's tunnel plus every tunnel remembered for a device, each once. */
export function tunnelsFor(remembered = []) {
  return [...new Set([`tcp:${SERVER_PORT} tcp:${SERVER_PORT}`, ...remembered])];
}

/** "tcp:8080 tcp:8080" as "8080", and "tcp:8081 tcp:8082" (device port, then this computer's) as "8081→8082". */
export function describeTunnel(tunnel) {
  const [device, computer] = tunnel.split(" ").map((side) => side.replace(/^tcp:/, ""));
  return device === computer ? device : `${device}→${computer}`;
}

/* ============================
   Running adb
============================ */

function log(message) {
  console.log(`${LOG_PREFIX} ${message}`);
}

/** Runs adb and returns its output, or null if it failed. */
function adbOutput(adb, args) {
  const result = spawnSync(adb, args, { encoding: "utf8", timeout: 10_000 });
  return result.status === 0 ? result.stdout : null;
}

/** Whether adb can be run at all. */
function adbAvailable(adb) {
  return spawnSync(adb, ["version"], { stdio: "ignore", timeout: 10_000 }).status === 0;
}

/**
 * Keeps the tunnels on every device until `stop()` is called: sets them on each
 * device as it connects, notes the device's tunnels every few seconds, and puts
 * them back when the device or adb comes back.
 */
function keepTunnels(adb) {
  /** serial → tunnels seen on it ("tcp:8082 tcp:8082"); never forgotten while running */
  const remembered = new Map();
  /** serials connected and ready ("device" state) as of the last device list */
  let online = new Set();
  let tracker = null;
  let retryTimer = null;
  let stopped = false;

  const setTunnels = (serial) => {
    const tunnels = tunnelsFor(remembered.get(serial));
    const failed = tunnels.filter((tunnel) => adbOutput(adb, ["-s", serial, "reverse", ...tunnel.split(" ")]) === null);
    const ports = tunnels.filter((t) => !failed.includes(t)).map(describeTunnel);
    if (ports.length) log(`${serial}: tunnels to this computer: ${ports.join(", ")}`);
    if (failed.length) log(`${serial}: couldn't set ${failed.join(", ")} (is the device unlocked and authorized?)`);
  };

  const remember = () => {
    for (const serial of online) {
      const list = adbOutput(adb, ["-s", serial, "reverse", "--list"]);
      if (list === null) continue;
      const known = new Set(remembered.get(serial));
      for (const tunnel of readReverseList(list)) known.add(tunnel);
      remembered.set(serial, [...known]);
    }
  };

  const onDevices = (devices) => {
    const ready = new Set(devices.filter((d) => d.state === "device").map((d) => d.serial));
    for (const serial of ready) if (!online.has(serial)) setTunnels(serial);
    for (const { serial, state } of devices) {
      if (state === "unauthorized" && !online.has(serial)) log(`${serial}: allow USB debugging on the device to set its tunnels`);
    }
    online = ready;
  };

  const track = () => {
    if (stopped) return;
    tracker = spawn(adb, ["track-devices"], { stdio: ["ignore", "pipe", "ignore"] });
    let buffer = "";
    tracker.stdout.setEncoding("utf8");
    tracker.stdout.on("data", (chunk) => {
      const { devices, rest } = readTrackDevices(buffer + chunk);
      buffer = rest;
      if (devices) onDevices(devices);
    });
    // adb's server stopped (adb kill-server, a crash): every tunnel is gone, so
    // treat every device as new when watching starts again
    tracker.on("exit", () => {
      tracker = null;
      online = new Set();
      if (!stopped) retryTimer = setTimeout(track, RETRY_MS);
    });
    tracker.on("error", () => {});
  };

  track();
  const rememberTimer = setInterval(remember, REMEMBER_EVERY_MS);

  return {
    stop() {
      stopped = true;
      clearInterval(rememberTimer);
      clearTimeout(retryTimer);
      tracker?.kill();
    },
  };
}

/* ============================
   Main
============================ */

function main(argv) {
  const [command, ...args] = argv;
  if (!command) {
    console.error(`${LOG_PREFIX} usage: node scripts/adb-tunnels.mjs <command> [args...]`);
    process.exit(2);
  }

  const adb = findAdb();
  const tunnels = adbAvailable(adb) ? keepTunnels(adb) : null;
  if (!tunnels) log("adb not found, so no USB tunnels: set ANDROID_HOME or put adb on the PATH to use a device");

  // npm puts the app's node_modules/.bin on the PATH; Windows needs a shell to run expo.cmd
  const child = spawn(command, args, { stdio: "inherit", shell: process.platform === "win32" });

  // Ctrl+C reaches the command too; let it shut down, then exit with it
  for (const signal of ["SIGINT", "SIGTERM"]) process.on(signal, () => {});

  child.on("error", (error) => {
    tunnels?.stop();
    console.error(`${LOG_PREFIX} couldn't run ${command}: ${error.message}`);
    process.exit(1);
  });
  child.on("exit", (code, signal) => {
    tunnels?.stop();
    process.exit(code ?? (signal ? 1 : 0));
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  main(process.argv.slice(2));
}
