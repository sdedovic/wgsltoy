import * as v from "valibot";
import { mountIslands } from "./islands/mount.tsx";
import { VerifyEmail } from "./islands/verify-email/VerifyEmail.tsx";

// The token is in the fragment, which the server never sees. Read it once, then drop it from the address
// bar and history, so it isn't left behind for a shared screen or a copied URL.
const token = window.location.hash.slice(1);
if (token !== "") {
  history.replaceState(null, "", window.location.pathname + window.location.search);
}

const url = v.pipe(v.string(), v.nonEmpty());

mountIslands(
  "verify-email",
  v.object({
    signedIn: v.picklist(["true", "false"]),
    verifyUrl: url,
    resendUrl: url,
    meUrl: url,
    loginUrl: url,
  }),
  ({ signedIn, ...urls }) => <VerifyEmail token={token} signedIn={signedIn === "true"} {...urls} />,
);
