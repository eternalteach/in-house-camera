import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, ApiError, describe, messageFor, type Camera, type Session } from "./api";
import { startLive, type LiveState } from "./live";
import { Field, Form, QR } from "./Login";

const statusText = { online: "켜짐", connecting: "연결 중", offline: "끊김", disabled: "꺼짐" } as const;

export function Cameras({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [cameras, setCameras] = useState<Camera[]>();
  const [error, setError] = useState("");
  const [large, setLarge] = useState("");
  const [sound, setSound] = useState("");
  const [dialog, setDialog] = useState<"add" | "phone" | "sessions">();

  const load = async () => {
    try {
      setCameras(await api.cameras());
      setError("");
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) onLoggedOut();
      else setError(messageFor(e));
    }
  };
  useEffect(() => {
    void load();
    const timer = setInterval(load, 3000);
    return () => clearInterval(timer);
    // load only uses setters and a stable callback
  }, []);

  const act = async (job: () => Promise<unknown>) => {
    try {
      await job();
      await load();
    } catch (e) {
      setError(messageFor(e));
    }
  };
  const closeDialog = () => {
    setDialog(undefined);
    void load();
  };
  const opened = cameras?.find((c) => c.id === large);

  return (
    <>
      <header>
        {opened ? (
          <button onClick={() => setLarge("")}>모두 보기</button>
        ) : (
          <>
            <button onClick={() => setDialog("add")}>카메라 추가</button>
            <button onClick={() => setDialog("phone")}>폰 연결</button>
          </>
        )}
        <span className="space" />
        <button onClick={() => setDialog("sessions")}>로그인한 기기</button>
        <button onClick={() => act(api.logout)}>로그아웃</button>
      </header>
      {error && (
        <p role="alert" className="error banner">
          {error}
        </p>
      )}
      {cameras?.length === 0 && (
        <p className="empty">
          아직 카메라가 없어요.
          <br />
          IP 카메라는 <b>카메라 추가</b>, 안드로이드 폰은 <b>폰 연결</b>을 눌러 주세요.
        </p>
      )}
      <main className={opened ? "grid one" : "grid"} data-count={Math.min(cameras?.length ?? 0, 4)}>
        {cameras?.map((c) => (
          // A hidden camera stays connected, so going back shows it at once.
          <Tile key={c.id} camera={c} large={c.id === large} hidden={!!opened && c.id !== large} sound={sound === c.id} onSound={(on) => setSound(on ? c.id : "")} onOpen={() => setLarge(c.id)} />
        ))}
      </main>
      {opened && (
        <Controls
          camera={opened}
          onSwitch={(on) => {
            if (on || confirm(`${opened.name} 카메라를 끌까요? 켤 때까지 아무도 볼 수 없어요.`)) void act(() => api.switchCamera(opened.id, on));
          }}
          onDelete={() => {
            if (confirm(`${opened.name} 카메라를 목록에서 지울까요? 되돌릴 수 없고, 다시 쓰려면 새로 등록해야 해요.`)) void act(() => api.deleteCamera(opened.id)).then(() => setLarge(""));
          }}
        />
      )}
      {dialog === "add" && <AddCamera onClose={closeDialog} />}
      {dialog === "phone" && <PairPhone current={cameras?.length ?? 0} onClose={closeDialog} />}
      {dialog === "sessions" && <Sessions onClose={closeDialog} />}
    </>
  );
}

function Tile(p: { camera: Camera; large: boolean; hidden: boolean; sound: boolean; onSound: (on: boolean) => void; onOpen: () => void }) {
  const video = useRef<HTMLVideoElement>(null);
  const [live, setLive] = useState<LiveState>({ kind: "connecting" });
  const [firstPicture, setFirstPicture] = useState<number>();
  const { camera } = p;
  const watch = camera.status === "online";

  useEffect(() => {
    const el = video.current;
    if (!watch || !el) return;
    const began = performance.now();
    const seen = () => setFirstPicture((performance.now() - began) / 1000);
    el.addEventListener("loadeddata", seen, { once: true });
    const stop = startLive(camera.id, el, setLive);
    return () => {
      el.removeEventListener("loadeddata", seen);
      stop();
    };
  }, [camera.id, watch]);

  // React sets the muted attribute only once, so the property is set here.
  useEffect(() => {
    if (video.current) video.current.muted = !p.sound;
  }, [p.sound]);

  let note: ReactNode;
  if (camera.status === "offline" && camera.kind === "phone") note = "폰에서 영상이 오지 않아요. 카메라 앱이 켜져 있는지 확인해 주세요.";
  else if (camera.status === "offline") note = describe(camera.reason || "camera_offline");
  else if (watch && live.kind === "ended") note = describe(live.error);
  else if (camera.status === "connecting" || (watch && live.kind !== "connected")) note = "연결하고 있어요";

  return (
    <section className={`tile ${camera.status}`} hidden={p.hidden}>
      <video ref={video} autoPlay playsInline muted />
      {note && <p className="note">{note}</p>}
      {!p.large && <button className="cover" aria-label={`${camera.name} 크게 보기`} onClick={p.onOpen} />}
      <footer>
        <i aria-hidden="true" />
        <b>{camera.name}</b>
        {camera.status !== "online" && <span>{statusText[camera.status]}</span>}
        {camera.health && (
          <span className={camera.health.battery <= 20 && !camera.health.charging ? "low" : ""}>
            배터리 {camera.health.battery}%{camera.health.charging ? " 충전 중" : ""}, {Math.round(camera.health.temperature)}°C
          </span>
        )}
        <span className="space" />
        {p.large && firstPicture !== undefined && watch && <span title="연결을 시작하고 첫 화면이 나올 때까지">첫 화면 {firstPicture.toFixed(1)}초</span>}
        {camera.audio && watch && (
          <button aria-label={`${camera.name} 소리 ${p.sound ? "끄기" : "켜기"}`} aria-pressed={p.sound} onClick={() => p.onSound(!p.sound)}>
            {p.sound ? "소리 켜짐" : "소리"}
          </button>
        )}
      </footer>
    </section>
  );
}

function Controls(p: { camera: Camera; onSwitch: (on: boolean) => void; onDelete: () => void }) {
  const off = p.camera.status === "disabled";
  return (
    <div className="controls">
      <button onClick={() => p.onSwitch(off)}>{off ? "카메라 켜기" : "카메라 끄기"}</button>
      <button className="danger" onClick={p.onDelete}>
        목록에서 지우기
      </button>
      {off && p.camera.kind === "rtsp" && <p className="hint">서버가 이 카메라와 연결을 끊었어요. 카메라 기기 자체는 켜져 있어요.</p>}
    </div>
  );
}

function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => ref.current?.showModal(), []);
  return (
    <dialog ref={ref} onClose={onClose} aria-label={title}>
      <h2>{title}</h2>
      {children}
    </dialog>
  );
}

function AddCamera({ onClose }: { onClose: () => void }) {
  const [name, setName] = useState("");
  const [url, setURL] = useState("");
  return (
    <Dialog title="IP 카메라 추가" onClose={onClose}>
      <Form
        action="추가"
        onSubmit={async () => (await api.addCamera(name, url), onClose())}
        cancel={
          <button type="button" onClick={onClose}>
            닫기
          </button>
        }
      >
        <Field label="이름" value={name} onChange={setName} placeholder="현관" />
        <Field
          label="RTSP 주소"
          value={url}
          onChange={setURL}
          placeholder="rtsp://아이디:비밀번호@192.168.0.31:554/stream1"
          hint="카메라 설명서나 제조사 앱에서 RTSP 주소를 찾아 주세요. 비밀번호는 서버에 암호화해 저장하고 다시 보여 주지 않아요."
        />
      </Form>
    </Dialog>
  );
}

function PairPhone({ current, onClose }: { current: number; onClose: () => void }) {
  const [before] = useState(current);
  const [pairing, setPairing] = useState<{ qr: string; expires_at: string }>();
  const [error, setError] = useState("");
  const [expired, setExpired] = useState(false);
  const make = async () => {
    setExpired(false);
    try {
      setPairing(await api.pairing());
    } catch (e) {
      setError(messageFor(e));
    }
  };
  useEffect(() => void make(), []);
  useEffect(() => {
    if (!pairing) return;
    const timer = setTimeout(() => setExpired(true), Math.max(0, Date.parse(pairing.expires_at) - Date.now()));
    return () => clearTimeout(timer);
  }, [pairing]);
  return (
    <Dialog title="안드로이드 폰 연결" onClose={onClose}>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {current > before ? (
        <p>폰이 연결됐어요. 잠시 뒤 영상이 나와요.</p>
      ) : expired ? (
        <p>
          10분이 지나 QR 코드가 끝났어요. <button onClick={make}>새로 만들기</button>
        </p>
      ) : (
        pairing && (
          <>
            <p>카메라로 쓸 폰에서 카메라 앱을 열고 이 QR 코드를 찍어 주세요. 10분 동안 한 번만 쓸 수 있어요.</p>
            <QR text={pairing.qr} alt="카메라 앱으로 찍을 QR 코드" />
          </>
        )
      )}
      <div className="actions">
        <button onClick={onClose}>닫기</button>
      </div>
    </Dialog>
  );
}

function Sessions({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<Session[]>();
  const [error, setError] = useState("");
  const load = () =>
    api.sessions().then(setList, (e: unknown) => {
      setError(messageFor(e));
    });
  useEffect(() => void load(), []);
  return (
    <Dialog title="로그인한 기기" onClose={onClose}>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      <ul className="sessions">
        {list?.map((s) => (
          <li key={s.id}>
            <div>
              <b>{s.address}</b> {s.current && "(지금 이 기기)"}
              <p className="hint">
                {new Date(s.created_at).toLocaleString("ko-KR")}, {deviceName(s.user_agent)}
              </p>
            </div>
            {!s.current && <button onClick={() => api.endSession(s.id).then(load, (e: unknown) => setError(messageFor(e)))}>끊기</button>}
          </li>
        ))}
      </ul>
      <p className="hint">끊으면 그 기기에서 보던 영상도 바로 멈춰요.</p>
      <div className="actions">
        <button onClick={onClose}>닫기</button>
      </div>
    </Dialog>
  );
}

function deviceName(agent: string): string {
  const system = /iPhone|iPad|Android|Windows|Mac OS|Linux/.exec(agent)?.[0] ?? "알 수 없는 기기";
  const browser = /Edg|SamsungBrowser|Firefox|Chrome|Safari/.exec(agent)?.[0] ?? "";
  return `${system} ${browser.replace("Edg", "Edge")}`.trim();
}
