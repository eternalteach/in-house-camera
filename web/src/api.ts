export type CameraStatus = "online" | "connecting" | "offline" | "disabled";

export interface Camera {
  id: string;
  kind: "rtsp" | "phone";
  name: string;
  status: CameraStatus;
  reason?: string;
  video?: string;
  audio?: string;
  viewers: number;
  health?: { battery: number; charging: boolean; temperature: number; at: string };
}

export interface Session {
  id: string;
  created_at: string;
  user_agent: string;
  address: string;
  current: boolean;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
  ) {
    super(code);
  }
}

export async function failure(res: Response): Promise<ApiError> {
  let code = "internal";
  if (res.headers.get("Content-Type")?.includes("json")) {
    const body = (await res.json()) as { error?: string };
    code = body.error ?? code;
  }
  return new ApiError(res.status, code);
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method };
  if (body !== undefined) {
    init.body = JSON.stringify(body);
    init.headers = { "Content-Type": "application/json" };
  }
  const res = await fetch("/api/v1" + path, init);
  if (!res.ok) throw await failure(res);
  return (res.status === 204 ? undefined : await res.json()) as T;
}

export const api = {
  setupStatus: () => call<{ needed: boolean }>("GET", "/setup/status"),
  setupAccount: (code: string, username: string, password: string) =>
    call<{ setup_token: string; totp_uri: string }>("POST", "/setup/account", { code, username, password }),
  setupConfirm: (setup_token: string, totp: string) => call<void>("POST", "/setup/confirm", { setup_token, totp }),
  login: (username: string, password: string) => call<{ mfa_token: string }>("POST", "/auth/login", { username, password }),
  totp: (mfa_token: string, code: string) => call<void>("POST", "/auth/mfa/totp", { mfa_token, code }),
  logout: () => call<void>("POST", "/auth/logout"),
  sessions: () => call<Session[]>("GET", "/sessions"),
  endSession: (id: string) => call<void>("DELETE", `/sessions/${id}`),
  cameras: () => call<Camera[]>("GET", "/cameras"),
  addCamera: (name: string, url: string) => call<{ id: string }>("POST", "/cameras", { name, url }),
  deleteCamera: (id: string) => call<void>("DELETE", `/cameras/${id}`),
  switchCamera: (id: string, on: boolean) => call<void>("POST", `/cameras/${id}/${on ? "enable" : "disable"}`),
  pairing: () => call<{ qr: string; expires_at: string }>("POST", "/devices/pairing", {}),
};

const messages: Record<string, string> = {
  wrong: "입력한 값이 맞지 않아요. 다시 확인해 주세요.",
  step_expired: "로그인 시간이 지났거나 여러 번 틀렸어요. 처음부터 다시 해 주세요.",
  blocked: "여러 번 틀려서 잠시 막혔어요. 15분 뒤에 다시 해 주세요.",
  setup_closed: "이미 계정이 있어요. 새로 고침한 뒤 로그인해 주세요.",
  password_too_short: "비밀번호는 12자 이상이어야 해요.",
  bad_request: "비어 있거나 너무 긴 칸이 있어요.",
  camera_scheme: "rtsp:// 또는 rtsps://로 시작하는 주소만 쓸 수 있어요.",
  camera_format: "주소 형식이 맞지 않아요. 비밀번호에 #, {, }가 있으면 %23, %7B, %7D로 바꿔 적어 주세요.",
  camera_name_unknown: "그 이름의 카메라를 찾지 못했어요. IP 주소로 적어 보세요.",
  camera_forbidden: "카메라로 쓸 수 없는 주소예요. 서버나 공유기의 주소가 아닌지 확인해 주세요.",
  camera_outside_subnets: "설정한 카메라 대역 밖의 주소예요. 서버의 CAMSERVER_CAMERA_SUBNETS 설정을 확인해 주세요.",
  camera_offline: "카메라에서 영상이 오지 않아요.",
  camera_disabled: "꺼 둔 카메라예요.",
  camera_unreachable: "카메라에 연결하지 못했어요. 주소와 비밀번호, 카메라 전원을 확인해 주세요.",
  go2rtc_unreachable: "영상 엔진(go2rtc)이 응답하지 않아요. 서버에서 컨테이너가 켜져 있는지 확인해 주세요.",
  go2rtc_too_old: "영상 엔진(go2rtc)이 1.9.12보다 낮아서 카메라를 연결하지 않았어요.",
  codec: "이 브라우저는 카메라의 영상 형식(H.265)을 보여 주지 못해요. 카메라 설정을 H.264로 바꿔 주세요.",
  busy: "동시에 보는 화면이 너무 많아요.",
};

export function messageFor(e: unknown): string {
  if (e instanceof ApiError) return messages[e.code] ?? `서버에서 오류가 났어요 (${e.code}).`;
  return "서버에 연결하지 못했어요. 같은 집 안 망에 있는지 확인해 주세요.";
}

export const describe = (code: string) => messageFor(new ApiError(0, code));
