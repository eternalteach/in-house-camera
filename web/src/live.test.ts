import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { startLive, type LiveState } from "./live";

// A stand-in for the browser's WebRTC, which jsdom does not have.
class FakePeer {
  static all: FakePeer[] = [];
  connectionState = "new";
  onconnectionstatechange: (() => void) | null = null;
  ontrack: ((e: unknown) => void) | null = null;
  closed = false;
  kinds: string[] = [];
  answer = "";
  constructor() {
    FakePeer.all.push(this);
  }
  addTransceiver(kind: string, init: { direction: string }) {
    this.kinds.push(`${kind}:${init.direction}`);
  }
  async createOffer() {
    return { type: "offer", sdp: "offer-sdp" };
  }
  async setLocalDescription() {}
  async setRemoteDescription(d: { sdp: string }) {
    this.answer = d.sdp;
  }
  close() {
    this.closed = true;
  }
  become(state: string) {
    this.connectionState = state;
    this.onconnectionstatechange?.();
  }
}

const answer = (status: number, body = "", headers: Record<string, string> = {}) => new Response(body || null, { status, headers });
let calls: { method: string; url: string }[] = [];
let next: () => Response;
let states: LiveState[] = [];

beforeEach(() => {
  vi.useFakeTimers();
  FakePeer.all = [];
  calls = [];
  states = [];
  next = () => answer(201, "answer-sdp", { Location: "/api/v1/cameras/c1/live/v1" });
  vi.stubGlobal("RTCPeerConnection", FakePeer);
  vi.stubGlobal("MediaStream", class {});
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    calls.push({ method: init?.method ?? "GET", url });
    return init?.method === "DELETE" ? answer(204) : next();
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const start = () => startLive("c1", document.createElement("video"), (s) => states.push(s));
const settle = () => vi.advanceTimersByTimeAsync(0);

test("asks to receive video and sound, and uses the answer", async () => {
  const stop = start();
  await settle();
  expect(FakePeer.all[0]?.kinds).toEqual(["video:recvonly", "audio:recvonly"]);
  expect(calls[0]).toEqual({ method: "POST", url: "/api/v1/cameras/c1/live" });
  expect(FakePeer.all[0]?.answer).toBe("answer-sdp");
  stop();
  await settle();
  expect(FakePeer.all[0]?.closed).toBe(true);
  expect(calls.at(-1)).toEqual({ method: "DELETE", url: "/api/v1/cameras/c1/live/v1" });
});

test("connects again after 1, 2, 4 and up to 30 seconds", async () => {
  next = () => answer(409, '{"error":"camera_offline"}', { "Content-Type": "application/json" });
  const stop = start();
  await settle();
  const waits: number[] = [];
  for (let tries = 1; tries <= 7; tries++) {
    let waited = 0;
    while (FakePeer.all.length === tries) {
      await vi.advanceTimersByTimeAsync(1000);
      waited += 1;
    }
    waits.push(waited);
  }
  expect(waits).toEqual([1, 2, 4, 8, 16, 30, 30]);
  expect(states.at(-1)).toMatchObject({ kind: "waiting", error: "camera_offline" });
  stop();
});

test("a lost connection starts again quickly", async () => {
  const stop = start();
  await settle();
  FakePeer.all[0]?.become("connected");
  expect(states.at(-1)?.kind).toBe("connected");
  FakePeer.all[0]?.become("failed");
  expect(FakePeer.all[0]?.closed).toBe(true);
  await vi.advanceTimersByTimeAsync(1000);
  expect(FakePeer.all.length).toBe(2);
  stop();
});

test("does not go on trying without a login or after stop", async () => {
  next = () => answer(401, '{"error":"login_needed"}', { "Content-Type": "application/json" });
  start();
  await vi.advanceTimersByTimeAsync(60_000);
  expect(FakePeer.all.length).toBe(1);
  expect(states.at(-1)).toMatchObject({ kind: "ended", error: "login_needed" });

  next = () => answer(409);
  const stop = start();
  await settle();
  stop();
  await vi.advanceTimersByTimeAsync(60_000);
  expect(FakePeer.all.length).toBe(2);
});
