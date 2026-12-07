---
name: 002-Email-Verification
title: Email Verification
created: 2026-12-03
depends_on: [001-Project-Layout]
supersedes: []
---

# ADR 002: Email Verification

## 1. Context

### 1.1 Background

Users give an email when they register, but nothing proves they own it, and the site has no way to send mail.

The model is already half there. `users.email_verification` is `pending` or `completed`. `Register` sets `pending`, `User.Apply` resets it to `pending` when the email changes, and `GET /me` returns it. Nothing ever sets `completed`.

Supabase's magic links get used up by mail scanners: Microsoft Safe Links and Mimecast open links before the user does, so the user's own click fails as expired ([Supabase troubleshooting](https://supabase.com/docs/guides/troubleshooting/otp-verification-failures-token-has-expired-or-otp_expired-errors-5ee4d0), [supabase/auth#1214](https://github.com/supabase/auth/issues/1214)).

Out of scope:

- Existing accounts are left as they are.
- Changing the email ([#5](https://github.com/sdedovic/wgsltoy/issues/5)).
- Password reset ([#4](https://github.com/sdedovic/wgsltoy/issues/4)).
- Case-insensitive usernames ([#3](https://github.com/sdedovic/wgsltoy/issues/3)) and emails ([#6](https://github.com/sdedovic/wgsltoy/issues/6)).

### 1.2 Glossary

- **Magic link** - `https://wgsltoy.com/verify-email#<token>`. Browsers never send the part after `#` to the server.

## 2. Proposal

### 2.1 Flow

1. On register, or when the email changes, the server mints a token and mails a magic link to the address.
2. `GET /verify-email` renders a page with a `verify-email` React island. The island reads the token from `location.hash`, clears the hash from the address bar with `history.replaceState`, and shows a "verify" button.
3. Pressing the button sends `POST /verify-email` with `{"token": "…"}` as JSON. If the token is valid, the server sets `completed` and answers `204`.
4. Verifying doesn't sign anyone in. A signed-in user goes to `/me`. Anyone else goes to `/login`, which says the email is verified.

The token sits in the fragment so a scanner that only fetches the URL never sees it, and it never reaches Caddy's logs. The button is there for scanners that also run the page's script: they don't click, so the token survives until a person does.

The island shows one of five things:

| State | Shown when |
|---|---|
| Verify button | The URL has a token |
| Verified | The POST succeeded, briefly, before redirecting |
| Link expired or invalid | The POST was rejected; a signed-in user gets a resend button |
| Already verified | The account was verified already |
| No token | The URL has no `#token`, e.g. it was copied without it |

### 2.2 Storage

Migration `000003_email_verifications`:

```sql
CREATE TABLE email_verifications (
    token_hash   bytea       PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    email        text        NOT NULL,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    consumed_at  timestamptz
);

CREATE INDEX idx_email_verifications_user_id_created_at ON email_verifications (user_id, created_at);
```

- The token is 32 bytes from `crypto/rand`, base64url, made like a session ID in `NewSession`. Only its SHA-256 hash is stored.
- `email` is the address the token was sent to. Confirming succeeds only if it still equals `users.email`, so a link sent to an old address can't verify a new one.
- `expires_at` is `created_at` plus 24 hours.
- A token can be used once. Confirming sets `consumed_at` instead of deleting the row, so the row still counts toward the rate limit.

The domain gets a `VerificationToken` entity and a `VerificationTokenRepository`: `Save`, `FindByTokenHash`, `CountByUserIDAndCreatedAtAfter`, and `DeleteByCreatedAtBefore`. `EmailVerification` is already the name of the status type.

A `VerificationService` owns the tokens: `Issue`, `Send`, `Request`, `Confirm`, and `DeleteStale`. `UserService` calls `Issue` inside the register and email-change transactions, and `Send` after they commit.

### 2.3 Resend and rate limit

While the status is `pending`, `/me` shows a "resend" button that sends `POST /me/verification`.

Every mint counts toward the limit, whether it comes from register, an email change, or a resend. A user gets at most 3 links in any 5 minutes and 10 in any 24 hours. Both counts come from `email_verifications.created_at`. Over the limit, the server answers `429` and sends nothing.

### 2.4 Cleanup worker

A goroutine started with the server's `fx` lifecycle runs hourly. It deletes rows whose `created_at` is more than 24 hours old. By then every token has expired and has left the rate-limit window.

### 2.5 Sending mail

- A `Mailer` port in `domain` with `SendVerification(ctx, to Email, username Username, link string) error`.
- A new infrastructure package, `internal/mail`, implements it twice, picked in `app/module.go` by `mail.provider`:
    - `log`, the dev default, writes the link to the zap logger.
    - `ses` calls Amazon SES's `SendEmail` API with `github.com/aws/aws-sdk-go-v2/service/sesv2`. The SDK reads its credentials and region from the standard `AWS_*` environment variables, and the sender comes from `mail.from` (`no-reply@wgsltoy.com`).
- `VerificationService` sends the mail in the request, right after the token row commits. That adds one SES API round trip to the request. Sending can't be handed to a worker, because only the token's hash is stored, and the raw token exists only during that request.
- Links are built from a new `app.url` setting, which defaults to `https://wgsltoy.com`, and is `http://localhost:8080` in dev. The request's host can't be used, since Anubis sits between Caddy and the app.
- If sending fails, the error is logged and the request still succeeds. The user can resend from `/me`.

### 2.6 The email

Subject: "Verify your email for WGSL Toy". The mail has an HTML part styled like the site, and a plain-text part with the same words for clients that don't render HTML. The parts are `web/templates/mail/verify-email.html` (`html/template`) and `verify-email.txt` (`text/template`).

The HTML part reuses the tokens in `web/src/site.css`, since the site layout and the mail should look like one product:

| Site | Mail |
|---|---|
| `--color-background` `#eee` page, `--color-text` `#111` text | Same |
| `--font-body` `system-ui, sans-serif` | `system-ui, -apple-system, "Segoe UI", Roboto, Helvetica, Arial, sans-serif`, since some clients don't know `system-ui` |
| Header: "WGSL Toy" with "*work in progress", 2px `#111` rule under it | Same, the title linking to the site |
| `button`: 2px `#111` border, 5px radius, `#f6f6f6` fill | The "Verify email" link styled the same way, padded for a finger |
| `--color-muted` `#666`, `--font-code` | The written-out link in monospace, the notes in muted grey |

Mail clients drop `<style>` blocks, CSS variables, and flexbox, so the template uses a fixed-width table with inline styles, with the values copied from `site.css` rather than referenced:

```html
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<title>Verify your email for WGSL Toy</title>
</head>
<body style="margin:0; padding:0; background:#eee;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#eee;">
<tr><td align="center" style="padding:16px;">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0"
         style="max-width:560px; font-family:system-ui,-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif; color:#111;">
    <tr><td style="padding:8px 0; border-bottom:2px solid #111;">
      <a href="{{.SiteURL}}" style="color:#111; text-decoration:none; font-size:28px; font-weight:bold;">WGSL Toy</a>
      <em style="font-size:14px; vertical-align:super;">*work in progress</em>
    </td></tr>
    <tr><td style="padding:32px 0 16px; font-size:16px; line-height:1.5;">
      <p style="margin:0 0 16px;">Hi {{.Username}},</p>
      <p style="margin:0 0 24px;">Confirm this is your email to finish setting up your WGSL Toy account.</p>
      <a href="{{.Link}}"
         style="display:inline-block; padding:8px 16px; border:2px solid #111; border-radius:5px; background:#f6f6f6; color:#111; text-decoration:none;">Verify email</a>
      <p style="margin:24px 0 4px; font-size:14px; color:#666;">Or open this link:</p>
      <p style="margin:0; font-size:14px; font-family:ui-monospace,Menlo,Consolas,monospace; word-break:break-all;">
        <a href="{{.Link}}" style="color:#111;">{{.Link}}</a>
      </p>
      <p style="margin:24px 0 0; font-size:14px; color:#666;">The link expires in 24 hours. If you didn't sign up for WGSL Toy, ignore this email.</p>
    </td></tr>
  </table>
</td></tr>
</table>
</body>
</html>
```

`SiteURL` and `Link` are built from the request's host, as above.

### 2.7 Rollout

1. **Terraform:**
   - An SES identity for `wgsltoy.com`, with its DKIM records in Route 53.
   - A custom MAIL FROM domain, `mail.wgsltoy.com`, with its MX and SPF records, so SPF aligns with the From domain as well as DKIM.
   - A `_dmarc` record with `p=none`, which only monitors.
   - An IAM user that may only send from that identity. Its access key is made by hand, so the secret stays out of the Terraform state, and goes in the box's environment, because Lightsail has no instance roles.
   - A request to AWS for production access. Until it's granted, SES only sends to verified addresses.
2. **One deploy:**
   - The migration, applied in the `just deploy` pause.
   - The code, with the OpenAPI spec regenerated by `just openapi`.
   - `MAIL_PROVIDER=ses`, `AWS_REGION=us-east-2`, `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` in the box's environment.

   Both hostnames proxy to the same server, so there is no separate staging step.

## 3. Alternatives

- **Token in the query string (`/verify-email?token=…`).** It needs no script, but every fetch, from scanners and link previewers included, sends the token to the server. It also lands in access logs.
- **Verifying as soon as the page loads, with no button.** It saves a click, but scanners that run scripts would use up the link, the failure behind Supabase's reports.
- **Signing in from the link.** It saves typing the password, but it turns the link into a login credential. Verifying only keeps a leaked link harmless beyond marking the address verified.
- **Token columns on `users`.** They allow only one live token per user, and they mix token state into the user row.
- **A signed token with no storage (HMAC with `app.secret`).** It can't be single use, and it gives the rate limit nothing to count.
