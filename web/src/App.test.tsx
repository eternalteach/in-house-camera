import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { App } from "./App";

vi.mock("./live", () => ({ startLive: () => () => {} }));

type Reply = { status?: number; body?: unknown };
let server: Record<string, (body: any) => Reply>;
let sent: { route: string; body: any }[];
const camera = { id: "c1", kind: "rtsp", name: "현관", status: "online", viewers: 0, video: "H264", audio: "PCMA" };

beforeEach(() => {
  sent = [];
  server = {
    "GET /setup/status": () => ({ body: { needed: false } }),
    "GET /cameras": () => ({ body: [camera] }),
    "GET /sessions": () => ({ body: [] }),
  };
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const route = `${init?.method ?? "GET"} ${url.replace("/api/v1", "")}`;
    const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
    sent.push({ route, body });
    const r = server[route]?.(body) ?? { status: 404, body: { error: "not_found" } };
    return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status ?? 200, headers: { "Content-Type": "application/json" } });
  });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

test("first start: code and password, then the QR code, then the cameras", async () => {
  let needed = true;
  let loggedIn = false;
  server["GET /setup/status"] = () => ({ body: { needed } });
  server["GET /cameras"] = () => (loggedIn ? { body: [] } : { status: 401, body: { error: "login_needed" } });
  server["POST /setup/account"] = (b) => (b.password.length < 12 ? { status: 400, body: { error: "password_too_short" } } : { body: { setup_token: "t", totp_uri: "otpauth://totp/x?secret=ABCD" } });
  server["POST /setup/confirm"] = () => {
    needed = false;
    loggedIn = true;
    return { status: 204 };
  };
  const user = userEvent.setup();
  render(<App />);
  await user.type(await screen.findByLabelText("설치 코드"), "CODE");
  await user.type(screen.getByLabelText("아이디"), "gb");
  await user.type(screen.getByLabelText("비밀번호"), "short");
  await user.type(screen.getByLabelText("비밀번호 한 번 더"), "short");
  await user.click(screen.getByRole("button", { name: "계정 만들기" }));
  expect(await screen.findByRole("alert")).toHaveProperty("textContent", "비밀번호는 12자 이상이어야 해요.");
  expect(screen.getByLabelText("아이디")).toHaveProperty("value", "gb");
  for (const label of ["비밀번호", "비밀번호 한 번 더"]) {
    await user.clear(screen.getByLabelText(label));
    await user.type(screen.getByLabelText(label), "long enough password");
  }
  await user.click(screen.getByRole("button", { name: "계정 만들기" }));
  expect(await screen.findByAltText("인증 앱에 등록할 QR 코드")).toBeTruthy();
  await user.type(screen.getByLabelText("인증 앱 숫자 6자리"), "123456");
  await user.click(screen.getByRole("button", { name: "확인" }));
  expect(await screen.findByText(/아직 카메라가 없어요/)).toBeTruthy();
  expect(sent.find((s) => s.route === "POST /setup/confirm")?.body).toEqual({ setup_token: "t", totp: "123456" });
});

test("passwords that differ are not sent", async () => {
  server["GET /setup/status"] = () => ({ body: { needed: true } });
  server["GET /cameras"] = () => ({ status: 401, body: { error: "login_needed" } });
  const user = userEvent.setup();
  render(<App />);
  await user.type(await screen.findByLabelText("설치 코드"), "CODE");
  await user.type(screen.getByLabelText("아이디"), "gb");
  await user.type(screen.getByLabelText("비밀번호"), "long enough password");
  await user.type(screen.getByLabelText("비밀번호 한 번 더"), "long enough passwore");
  await user.click(screen.getByRole("button", { name: "계정 만들기" }));
  expect((await screen.findByRole("alert")).textContent).toContain("서로 달라요");
  expect(sent.some((s) => s.route === "POST /setup/account")).toBe(false);
});

test("login with password and one-time code, with a clear message when blocked", async () => {
  let loggedIn = false;
  let blocked = true;
  server["GET /cameras"] = () => (loggedIn ? { body: [camera] } : { status: 401, body: { error: "login_needed" } });
  server["POST /auth/login"] = () => (blocked ? { status: 429, body: { error: "blocked" } } : { body: { mfa_token: "m" } });
  server["POST /auth/mfa/totp"] = () => {
    loggedIn = true;
    return { status: 204 };
  };
  const user = userEvent.setup();
  render(<App />);
  await user.type(await screen.findByLabelText("아이디"), "gb");
  await user.type(screen.getByLabelText("비밀번호"), "pw");
  await user.click(screen.getByRole("button", { name: "로그인" }));
  expect((await screen.findByRole("alert")).textContent).toContain("15분");
  blocked = false;
  await user.click(screen.getByRole("button", { name: "로그인" }));
  await user.type(await screen.findByLabelText("인증 앱 숫자 6자리"), "123456");
  await user.click(screen.getByRole("button", { name: "확인" }));
  expect(await screen.findByText("현관")).toBeTruthy();
});

test("add an IP camera and see why an address is refused", async () => {
  server["POST /cameras"] = (b) => (b.url.includes("127") ? { status: 400, body: { error: "camera_forbidden" } } : { status: 201, body: { id: "c2" } });
  const user = userEvent.setup();
  render(<App />);
  await user.click(await screen.findByRole("button", { name: "카메라 추가" }));
  const dialog = screen.getByRole("dialog");
  await user.type(within(dialog).getByLabelText("이름"), "마당");
  await user.type(within(dialog).getByLabelText("RTSP 주소"), "rtsp://127.0.0.1/x");
  await user.click(within(dialog).getByRole("button", { name: "추가" }));
  expect((await within(dialog).findByRole("alert")).textContent).toContain("카메라로 쓸 수 없는 주소");
  await user.clear(within(dialog).getByLabelText("RTSP 주소"));
  await user.type(within(dialog).getByLabelText("RTSP 주소"), "rtsp://192.168.0.31/x");
  await user.click(within(dialog).getByRole("button", { name: "추가" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(sent.filter((s) => s.route === "POST /cameras").at(-1)?.body).toEqual({ name: "마당", url: "rtsp://192.168.0.31/x" });
});

test("connect a phone with a QR code", async () => {
  server["POST /devices/pairing"] = () => ({ body: { qr: "ihcam://pair?v=1", expires_at: new Date(Date.now() + 600_000).toISOString() } });
  const user = userEvent.setup();
  render(<App />);
  await user.click(await screen.findByRole("button", { name: "폰 연결" }));
  expect(await screen.findByAltText("카메라 앱으로 찍을 QR 코드")).toBeTruthy();
});

test("open one camera large, switch it off after a question, and on again", async () => {
  let status = "online";
  server["GET /cameras"] = () => ({ body: [{ ...camera, status }] });
  server["POST /cameras/c1/disable"] = () => {
    status = "disabled";
    return { status: 204 };
  };
  server["POST /cameras/c1/enable"] = () => {
    status = "online";
    return { status: 204 };
  };
  const ask = vi.fn(() => false);
  vi.stubGlobal("confirm", ask);
  const user = userEvent.setup();
  render(<App />);
  await user.click(await screen.findByRole("button", { name: "현관 크게 보기" }));
  await user.click(screen.getByRole("button", { name: "카메라 끄기" }));
  expect(ask).toHaveBeenCalled();
  expect(sent.some((s) => s.route.endsWith("/disable"))).toBe(false);
  ask.mockReturnValue(true);
  await user.click(screen.getByRole("button", { name: "카메라 끄기" }));
  expect(await screen.findByText("꺼짐")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "카메라 켜기" }));
  await waitFor(() => expect(screen.queryByText("꺼짐")).toBeNull());
  await user.click(screen.getByRole("button", { name: "모두 보기" }));
  expect(screen.getByRole("button", { name: "현관 크게 보기" })).toBeTruthy();
});

test("only one camera has sound at a time", async () => {
  server["GET /cameras"] = () => ({ body: [camera, { ...camera, id: "c2", name: "거실" }] });
  const user = userEvent.setup();
  const { container } = render(<App />);
  await user.click(await screen.findByRole("button", { name: "현관 소리 켜기" }));
  await user.click(screen.getByRole("button", { name: "거실 소리 켜기" }));
  const muted = [...container.querySelectorAll("video")].map((v) => v.muted);
  expect(muted).toEqual([true, false]);
});

test("a session that ended leads to the login page", async () => {
  let ended = false;
  server["GET /cameras"] = () => (ended ? { status: 401, body: { error: "login_needed" } } : { body: [camera] });
  server["POST /auth/logout"] = () => {
    ended = true;
    return { status: 204 };
  };
  const user = userEvent.setup();
  render(<App />);
  await user.click(await screen.findByRole("button", { name: "로그아웃" }));
  expect(await screen.findByRole("button", { name: "로그인" })).toBeTruthy();
});
