import { useEffect, useState } from "react";
import { ApiError, request } from "../../api.ts";

export interface VerifyEmailProps {
  /** The token from the link's fragment, empty when there was none. */
  readonly token: string;
  readonly signedIn: boolean;
  readonly verifyUrl: string;
  readonly resendUrl: string;
  readonly meUrl: string;
  readonly loginUrl: string;
}

type State =
  | { readonly kind: "ready" }
  | { readonly kind: "sending" }
  | { readonly kind: "verified" }
  | { readonly kind: "already-verified" }
  | { readonly kind: "invalid" }
  | { readonly kind: "resent" }
  | { readonly kind: "failed"; readonly message: string };

// long enough to read "verified" before leaving
const REDIRECT_DELAY_MS = 1500;

/**
 * Verifies an email with the token from a verification link. It waits for a click rather than sending on
 * load, since mail scanners that run scripts would otherwise use the link up before the person does.
 */
export function VerifyEmail({
  token,
  signedIn,
  verifyUrl,
  resendUrl,
  meUrl,
  loginUrl,
}: VerifyEmailProps) {
  const [state, setState] = useState<State>({ kind: "ready" });
  const next = signedIn ? meUrl : `${loginUrl}?notice=verified`;

  useEffect(() => {
    if (state.kind !== "verified") {
      return;
    }
    const timer = setTimeout(() => {
      window.location.assign(next);
    }, REDIRECT_DELAY_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [state.kind, next]);

  async function verify() {
    setState({ kind: "sending" });
    try {
      await request("POST", verifyUrl, { token });
      setState({ kind: "verified" });
    } catch (error) {
      setState(failure(error, { INVALID_TOKEN: "invalid", ALREADY_VERIFIED: "already-verified" }));
    }
  }

  async function resend() {
    setState({ kind: "sending" });
    try {
      await request("POST", resendUrl, {});
      setState({ kind: "resent" });
    } catch (error) {
      setState(failure(error, { ALREADY_VERIFIED: "already-verified" }));
    }
  }

  if (token === "") {
    return <p>This link is missing its code. Open the link from the email again.</p>;
  }

  switch (state.kind) {
    case "ready":
    case "sending":
      return (
        <p>
          <button type="button" disabled={state.kind === "sending"} onClick={() => void verify()}>
            verify email
          </button>
        </p>
      );
    case "verified":
      return <p role="status">Email verified.</p>;
    case "already-verified":
      return (
        <p role="status">
          This email is already verified. <a href={next}>continue</a>
        </p>
      );
    case "invalid":
      return (
        <p className="error" role="alert">
          This link is invalid or has expired.{" "}
          {signedIn ? (
            <button type="button" onClick={() => void resend()}>
              send a new link
            </button>
          ) : (
            <>
              <a href={loginUrl}>Log in</a> to send a new one.
            </>
          )}
        </p>
      );
    case "resent":
      return <p role="status">A new link is on its way. Check your inbox.</p>;
    case "failed":
      return (
        <p className="error" role="alert">
          {state.message}
        </p>
      );
  }
}

// failure is the state for an error, by the server's errorClass when it's one the page handles itself.
function failure(error: unknown, handled: Partial<Record<string, State["kind"]>>): State {
  if (error instanceof ApiError) {
    const kind = handled[error.errorClass];
    if (kind === "invalid" || kind === "already-verified") {
      return { kind };
    }
    return { kind: "failed", message: error.message };
  }
  return { kind: "failed", message: "Something went wrong, try again." };
}
