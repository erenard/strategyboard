# Outbound mail: the Resend Email API

The binary sends two mails — the registration confirmation and the forgotten-password reset — through
`website/mail` (`Notifier.Welcome`, `Notifier.SendPassword`). `mail.provider` names the transport:

| Provider | Transport | Used by |
| --- | --- | --- |
| `mock` | the messages stay in process memory (`mail.Mock`) | dev, staging, every gate |
| `smtp` | `net/smtp` to `mail.smtp`'s host:port | nothing today; kept as the escape hatch |
| `resend` | one HTTPS POST to `https://api.resend.com/emails` (`mail.Resend`) | production |

`mail.provider` is Go-only — Play had one transport and picked its mock with `mail.smtp=mock`. When nothing
names a provider it is derived from `mail.smtp`, so a config that carries only Play's key keeps behaving:
`mock` (or nothing) stays in memory, a host stays SMTP.

Nothing listens on the host. The app makes one request per mail, so there is no MTA, no privileged port and no
credential file outside the configuration.

## Why not SMTP

Resend has no SMTP endpoint, so there is no host:port to point `mail.smtp` at — the API call is the only way
through. `mail.SMTP` could not reach any authenticated provider anyway: it dials plain TCP and never issues
`STARTTLS` (`website/mail/mail.go`), and `net/smtp`'s `PlainAuth` refuses to send credentials over a cleartext
connection to a host that is not loopback.

## Before the first mail

1. **Resend account** — an API key (`re_...`) from the dashboard.
2. **Verified domain** — `account.strategyboard.net` verified in Resend, with the DKIM/SPF/DMARC records Resend
   shows published in the Gandi zone under that subdomain. An unverified domain answers `400`, and every mail
   then flashes `Oops ... (the email cannot be sent)`.
3. **Sender** — `noreply@account.strategyboard.net`, on that verified domain, matching `mail.from`. The site
   itself answers on `www.strategyboard.net`; the sending domain is deliberately a separate one, so the mail
   records never collide with the web block.
4. **Quota** — the free plan is 100 mails/day and 3,000/month, and 10 requests/second; inbound and bounced mail
   counts against it too. `GET /confirmation/{uuid}` is a `VIEWER` route reachable anonymously and sends a mail
   on every hit, so a visitor can spend the day's quota; that answers the flash, not a crash, but it is worth
   watching.

## The configuration

`/etc/strategyboard.conf` — the file is untracked and 0600 owned by `eric`, exactly like `application.secret`
and `openttd.password`, which is why the api key belongs in it rather than in a separate credential file:

```
mail.provider=resend
mail.api.key=re_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
mail.from=noreply@account.strategyboard.net
mail.from.name=Strategy Board Notifier
mail.replyTo.name=Do not reply
```

`SB_MAIL_API_KEY` overrides `mail.api.key` with the same precedence every `SB_` key has. Startup refuses
`mail.provider=resend` without a key rather than letting the first signup fail. `mail.from` must be an address
on the verified sending domain: Play's default, `root@strategyboard.net`, is not one and would be refused.

Dev and staging leave `mail.provider` unset (their `mail.smtp=mock` derives `mock`), so `make staging`, the
nginx gate and the suites never touch the network.

## What a send costs, and how it fails

One POST per mail: `Authorization: Bearer <api key>`, the `Name <email>` form for `from`, the recipient array
for `to`, `subject`, `text` byte-for-byte the notifier's string, `reply_to`, and a `kind` tag
(`welcome` / `password-reset`) so the two notifications are separable in Resend's log. Every request carries an
`Idempotency-Key`, so a retry above the transport cannot become a second mail. The budget is 5 s and nothing is
retried inside `Send`.

| Failure | Answer | What the app does |
| --- | --- | --- |
| Bad or revoked key | `401` | flash `Oops ... (the email cannot be sent)` |
| Sender or domain not verified | `400` | same flash; the reason is logged |
| Quota exhausted | `429` | same flash |
| Timeout or connection failure | no answer | same flash |

`SendPassword` changes the password only after the send succeeds (`website/controllers/users.go`), so a failed mail
leaves the account untouched. There is no queue: nothing arrives later.

## Verification, in order

1. `systemctl restart strategyboard` — the log must not refuse the config (`mail.provider=resend needs
   mail.api.key` is the one refusal).
2. Probe the endpoint directly:
   ```sh
   curl -sS -X POST https://api.resend.com/emails \
     -H "Authorization: Bearer $(grep '^mail.api.key=' /etc/strategyboard.conf | cut -d= -f2)" \
     -H 'Content-Type: application/json' \
     -d '{"from":"Strategy Board Notifier <noreply@account.strategyboard.net>","to":["you@example.com"],
          "subject":"probe","text":"probe","tags":[{"name":"kind","value":"welcome"}]}'
   ```
   A `{"id": "..."}` answer means the credential, the sender and the domain are all accepted.
3. The app's own path, over plain http to `:8080` so gorilla/csrf's TLS rule does not apply:
   `curl -X POST -d 'email=probe@example.com' http://localhost:8080/forgottenPassword` — the flash must read
   `A new password has been sent to you !`, and Resend's log must show the mail tagged
   `kind=password-reset`. Use a throwaway account: that action resets the user's password.
4. The failure path: point `mail.api.key` at a wrong value, repeat 3, and the flash must read
   `Oops ... (the email cannot be sent)` while the stored password stays unchanged. Restore the key.

## Optional: delivery events

Resend posts webhook events (sent, delivered, opened, clicked, bounced). Receiving them needs a POST route
mounted outside gorilla/csrf — the middleware requires an `Origin` or a same-origin https `Referer`, which
Resend does not send — and no DDL is allowed, so events would land in the app log or Resend's dashboard, not in
a table. The free plan allows one webhook endpoint.

## Rollback

`mail.provider=mock` in `/etc/strategyboard.conf` and restart: the binary stops touching the network and the
gates were never affected. Rotate the api key in Resend and update the file; the old key leaves no trace on the
host beyond the file itself.
