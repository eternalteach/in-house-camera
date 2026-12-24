import { useEffect, useState } from "react";
import { api, messageFor } from "./api";
import { Cameras } from "./Cameras";
import { Login, Setup } from "./Login";

export function App() {
  const [page, setPage] = useState<"start" | "setup" | "login" | "cameras">("start");
  const [error, setError] = useState("");
  const start = async () => {
    setError("");
    try {
      setPage((await api.setupStatus()).needed ? "setup" : "cameras");
    } catch (e) {
      setError(messageFor(e));
    }
  };
  useEffect(() => void start(), []);

  switch (page) {
    case "setup":
      return <Setup onDone={() => setPage("cameras")} />;
    case "login":
      return <Login onDone={() => setPage("cameras")} />;
    case "cameras":
      return <Cameras onLoggedOut={() => setPage("login")} />;
    default:
      return error ? (
        <main className="card">
          <p role="alert" className="error">
            {error}
          </p>
          <button onClick={start}>다시 시도</button>
        </main>
      ) : null;
  }
}
