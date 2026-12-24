import QRCode from "qrcode";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { api, messageFor } from "./api";

export function Field(props: { label: string; value: string; onChange: (v: string) => void; type?: string; autoComplete?: string; inputMode?: "numeric"; hint?: ReactNode; placeholder?: string }) {
  return (
    <div className="field">
      <label>
        <span>{props.label}</span>
        <input
          required
          type={props.type ?? "text"}
          value={props.value}
          autoComplete={props.autoComplete ?? "off"}
          inputMode={props.inputMode}
          placeholder={props.placeholder}
          autoCapitalize="none"
          spellCheck={false}
          onChange={(e) => props.onChange(e.target.value)}
        />
      </label>
      {props.hint && <p className="hint">{props.hint}</p>}
    </div>
  );
}

/** A form that shows why the server refused, and keeps what was typed. */
export function Form(props: { action: string; onSubmit: () => Promise<void>; children: ReactNode; cancel?: ReactNode }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      await props.onSubmit();
    } catch (err) {
      setError(err instanceof FormError ? err.message : messageFor(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit}>
      {props.children}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      <div className="actions">
        {props.cancel}
        <button className="primary" disabled={busy}>
          {props.action}
        </button>
      </div>
    </form>
  );
}

export class FormError extends Error {}

export function QR({ text, alt }: { text: string; alt: string }) {
  const [src, setSrc] = useState("");
  useEffect(() => {
    let current = true;
    void QRCode.toDataURL(text, { margin: 2, width: 480 }).then((url) => current && setSrc(url));
    return () => {
      current = false;
    };
  }, [text]);
  return src ? <img className="qr" src={src} alt={alt} /> : null;
}

const CodeField = (p: { value: string; onChange: (v: string) => void }) => (
  <Field label="인증 앱 숫자 6자리" value={p.value} onChange={(v) => p.onChange(v.replace(/\D/g, "").slice(0, 6))} inputMode="numeric" autoComplete="one-time-code" />
);

export function Setup({ onDone }: { onDone: () => void }) {
  const [code, setCode] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [pending, setPending] = useState<{ setup_token: string; totp_uri: string }>();
  const [totp, setTotp] = useState("");

  if (pending) {
    const secret = new URL(pending.totp_uri).searchParams.get("secret") ?? "";
    return (
      <main className="card">
        <h1>인증 앱 등록</h1>
        <p>Google Authenticator 같은 인증 앱으로 QR 코드를 찍고, 앱에 나온 숫자를 넣어 주세요. 다음부터 로그인할 때마다 이 숫자가 필요해요.</p>
        <Form action="확인" onSubmit={async () => (await api.setupConfirm(pending.setup_token, totp), onDone())}>
          <QR text={pending.totp_uri} alt="인증 앱에 등록할 QR 코드" />
          <details>
            <summary>QR 코드를 찍을 수 없나요?</summary>
            <p>
              인증 앱에 이 키를 직접 넣으세요: <code>{secret.replace(/(.{4})/g, "$1 ")}</code>
            </p>
          </details>
          <CodeField value={totp} onChange={setTotp} />
        </Form>
      </main>
    );
  }
  return (
    <main className="card">
      <h1>처음 설정</h1>
      <p className="notice">인증서 경고를 넘기고 들어왔다면 여기서 멈추세요. 서버의 인증서를 이 기기에 먼저 설치한 뒤, 경고 없이 열리는지 확인해 주세요.</p>
      <Form
        action="계정 만들기"
        onSubmit={async () => {
          if (password !== again) throw new FormError("비밀번호 두 개가 서로 달라요.");
          setPending(await api.setupAccount(code, username, password));
        }}
      >
        <Field label="설치 코드" value={code} onChange={setCode} hint="서버 로그의 setup_code 값이에요." />
        <Field label="아이디" value={username} onChange={setUsername} autoComplete="username" />
        <Field label="비밀번호" type="password" value={password} onChange={setPassword} autoComplete="new-password" hint="12자 이상으로 정해 주세요." />
        <Field label="비밀번호 한 번 더" type="password" value={again} onChange={setAgain} autoComplete="new-password" />
      </Form>
    </main>
  );
}

export function Login({ onDone }: { onDone: () => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [token, setToken] = useState("");
  const [code, setCode] = useState("");
  if (token) {
    return (
      <main className="card">
        <h1>인증 앱 확인</h1>
        <Form
          key="code"
          action="확인"
          onSubmit={async () => (await api.totp(token, code), onDone())}
          cancel={
            <button type="button" onClick={() => (setToken(""), setCode(""))}>
              처음부터
            </button>
          }
        >
          <CodeField value={code} onChange={setCode} />
        </Form>
      </main>
    );
  }
  return (
    <main className="card">
      <h1>집 카메라</h1>
      <Form key="password" action="로그인" onSubmit={async () => setToken((await api.login(username, password)).mfa_token)}>
        <Field label="아이디" value={username} onChange={setUsername} autoComplete="username" />
        <Field label="비밀번호" type="password" value={password} onChange={setPassword} autoComplete="current-password" />
      </Form>
    </main>
  );
}
