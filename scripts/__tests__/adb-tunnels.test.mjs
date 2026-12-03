// Run with: node --test "scripts/**/*.test.mjs" (from the repo root)
import assert from "node:assert/strict";
import path from "node:path";
import { describe, it } from "node:test";

import { SERVER_PORT, describeTunnel, findAdb, readReverseList, readTrackDevices, tunnelsFor } from "../adb-tunnels.mjs";

const message = (body) => body.length.toString(16).padStart(4, "0") + body;

describe("readTrackDevices", () => {
  it("reads one device list", () => {
    const { devices, rest } = readTrackDevices(message("0123456789ABCDEF\tdevice\nemulator-5554\toffline\n"));
    assert.deepEqual(devices, [
      { serial: "0123456789ABCDEF", state: "device" },
      { serial: "emulator-5554", state: "offline" },
    ]);
    assert.equal(rest, "");
  });

  it("keeps the latest of several lists", () => {
    const { devices } = readTrackDevices(message("a\tunauthorized\n") + message("a\tdevice\n"));
    assert.deepEqual(devices, [{ serial: "a", state: "device" }]);
  });

  it("reads no devices as an empty list", () => {
    assert.deepEqual(readTrackDevices("0000").devices, []);
  });

  it("waits for the rest of a message that arrives in pieces", () => {
    const whole = message("a\tdevice\n");
    const first = readTrackDevices(whole.slice(0, 6));
    assert.equal(first.devices, null);
    assert.deepEqual(readTrackDevices(first.rest + whole.slice(6)).devices, [{ serial: "a", state: "device" }]);
  });
});

describe("readReverseList", () => {
  it("reads USB and emulator tunnels", () => {
    const list = "UsbFfs tcp:8082 tcp:8082\nhost-17 tcp:8081 tcp:8082\n";
    assert.deepEqual(readReverseList(list), ["tcp:8082 tcp:8082", "tcp:8081 tcp:8082"]);
  });

  it("ignores blank and other lines", () => {
    assert.deepEqual(readReverseList("\nUsbFfs localabstract:x tcp:1\n"), []);
  });
});

describe("tunnelsFor", () => {
  it("always includes the server's port", () => {
    assert.deepEqual(tunnelsFor(), [`tcp:${SERVER_PORT} tcp:${SERVER_PORT}`]);
  });

  it("adds remembered tunnels, each once", () => {
    assert.deepEqual(tunnelsFor(["tcp:8080 tcp:8080", "tcp:8082 tcp:8082"]), ["tcp:8080 tcp:8080", "tcp:8082 tcp:8082"]);
  });
});

describe("describeTunnel", () => {
  it("names a tunnel by its port", () => {
    assert.equal(describeTunnel("tcp:8080 tcp:8080"), "8080");
  });

  it("shows both ports when they differ", () => {
    assert.equal(describeTunnel("tcp:8081 tcp:8082"), "8081→8082");
  });
});

describe("findAdb", () => {
  it("uses the SDK's adb when ANDROID_HOME has one", () => {
    const adb = path.join("/sdk", "platform-tools", "adb");
    assert.equal(findAdb({ ANDROID_HOME: "/sdk" }, (p) => p === adb, "linux"), adb);
  });

  it("names adb.exe on Windows", () => {
    const adb = path.join("C:\\sdk", "platform-tools", "adb.exe");
    assert.equal(findAdb({ ANDROID_SDK_ROOT: "C:\\sdk" }, (p) => p === adb, "win32"), adb);
  });

  it("falls back to adb on the PATH", () => {
    assert.equal(findAdb({}, () => false, "linux"), "adb");
  });
});
