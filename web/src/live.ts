import { ApiError, failure } from "./api";

export type LiveState =
  | { kind: "connecting" }
  | { kind: "connected" }
  | { kind: "waiting"; error: string } // tries again by itself
  | { kind: "ended"; error: string };

const FIRST_WAIT = 1000;
const LONGEST_WAIT = 30_000;

/** Shows a camera in a video element until the returned function is called. */
export function startLive(camera: string, video: HTMLVideoElement, onState: (s: LiveState) => void): () => void {
  let stopped = false;
  let wait = FIRST_WAIT;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let endCurrent = () => {};

  const retry = (error: string) => {
    if (stopped) return;
    endCurrent();
    onState({ kind: "waiting", error });
    timer = setTimeout(connect, wait);
    wait = Math.min(wait * 2, LONGEST_WAIT);
  };

  const connect = async () => {
    onState({ kind: "connecting" });
    const pc = new RTCPeerConnection();
    let location: string | null = null;
    let ended = false;
    const leave = () => {
      // Tells the server at once. Without this it notices only after a while.
      if (location) void fetch(location, { method: "DELETE", keepalive: true }).catch(() => undefined);
      location = null;
    };
    endCurrent = () => {
      ended = true;
      pc.onconnectionstatechange = null;
      pc.close();
      leave();
    };
    const stream = new MediaStream();
    pc.ontrack = (e) => {
      stream.addTrack(e.track);
      if (video.srcObject !== stream) video.srcObject = stream;
    };
    pc.onconnectionstatechange = () => {
      if (pc.connectionState === "connected") {
        wait = FIRST_WAIT;
        onState({ kind: "connected" });
      } else if (pc.connectionState === "failed" || pc.connectionState === "disconnected" || pc.connectionState === "closed") {
        retry("lost");
      }
    };
    try {
      pc.addTransceiver("video", { direction: "recvonly" });
      pc.addTransceiver("audio", { direction: "recvonly" });
      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);
      const res = await fetch(`/api/v1/cameras/${camera}/live`, {
        method: "POST",
        headers: { "Content-Type": "application/sdp" },
        body: offer.sdp ?? "",
      });
      if (!res.ok) throw await failure(res);
      location = res.headers.get("Location");
      const sdp = await res.text();
      if (ended) return leave();
      await pc.setRemoteDescription({ type: "answer", sdp });
    } catch (e) {
      if (ended) return;
      const code = e instanceof ApiError ? e.code : "network";
      if (code === "login_needed" || code === "not_found" || code === "codec") {
        endCurrent();
        onState({ kind: "ended", error: code });
        return;
      }
      retry(code);
    }
  };

  void connect();
  return () => {
    stopped = true;
    clearTimeout(timer);
    endCurrent();
    video.srcObject = null;
  };
}
