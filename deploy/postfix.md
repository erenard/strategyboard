# Outbound mail: Postfix on localhost:25, relayed to Brevo

The binary sends two mails — the registration confirmation and the forgotten-password reset — through
`src/mail` (`Notifier.Welcome`, `Notifier.SendPassword`). `mail.smtp` names the transport: `mock` keeps the
messages in process memory (dev, staging, every gate), anything else is a real SMTP host:port. Production
points it at `localhost:25`, a Postfix listener that accepts loopback submissions and relays them to Brevo's
SMTP relay over TLS.

Two facts make the relay necessary rather than cosmetic:

- `mail.SMTP.Send` dials plain TCP and never issues `STARTTLS` (`src/mail/mail.go:93`), and `net/smtp`'s
  `PlainAuth` refuses to send credentials unless the connection is TLS **or** the host is loopback. So
  `mail.smtp=smtp-relay.brevo.com:587` answers `unencrypted connection`; Postfix performs the encrypted hop,
  and the app authenticates nothing.
- OVH blocks outbound port 25 on VPS. 587 is open, so the upstream hop is Brevo's submission port. The
  submission itself is local, so a signup POST never waits on the provider: Postfix queues and retries.

## Files on the host

| Path | Owner | What it is |
| --- | --- | --- |
| `/etc/postfix/main.cf` | root:root 0644 | the listener and relay settings, applied with `postconf -e` |
| `/etc/postfix/sasl_passwd` | root:root 0600 | Brevo login + SMTP key, typed on the host |
| `/etc/postfix/sasl_passwd.db` | root:root 0600 | the `postmap` form Postfix reads |
| `/etc/strategyboard.conf` | eric:eric 0600 | `mail.smtp=localhost:25`, `mail.from=noreply@strategyboard.net` |

The credentials never reach git, the app config, or the shell history. `SB_MAIL_USER` / `SB_MAIL_PASSWORD`
stay unset: `main.go`'s `mailSender` would hand them to `smtp.PlainAuth`, and the loopback listener needs no
AUTH — Postfix authenticates upstream with its own SASL maps.

## Before touching the host

1. **Brevo account** — Settings → SMTP gives the **SMTP login** (the account address, or a generated
   `<id>@smtp-brevo.com`) and an **SMTP key**. The key is not the API key.
2. **Sender** — create `noreply@strategyboard.net` as a transactional sender. An unverified sender is refused
   with a `550` at the relay, so this comes before the first mail.
3. **Authenticate the domain in the Gandi zone** — Brevo shows Brevo code (TXT), DKIM (two CNAMEs at
   `brevo1._domainkey` / `brevo2._domainkey`, or one TXT) and DMARC (TXT). Add them in Gandi's *DNS Records*
   tab; Brevo's automatic authentication can do it for you if it detects Gandi. Relay mail carries Brevo's
   envelope sender, so no SPF record for `strategyboard.net` is needed — DKIM is what authenticates the
   `From` domain. Publish whatever SPF entry your Brevo screen shows, if it shows one.
4. `dpkg -l 'exim4*'` — Debian's default MTA may already hold `:25`. Installing postfix removes it.
5. `nc -z -w5 smtp-relay.brevo.com 587` must succeed. Port 25 stays blocked outbound and is never used.

## Install, without prompts

```sh
debconf-set-selections <<'EOF'
postfix postfix/main_mailer_type select Local
postfix postfix/mailname string www.strategyboard.net
EOF
apt-get install -y postfix ca-certificates
```

`Local` is deliberate: the debconf answer only decides the initial `main.cf`, and the restrictions arrive in
the next step, so the install never leaves a wider-open config behind.

## Credentials, typed on the host

`cat` rather than an argument, so the key never lands in the history file:

```sh
cat > /etc/postfix/sasl_passwd
[smtp-relay.brevo.com]:587 THE_SMTP_LOGIN:THE_SMTP_KEY
# Ctrl-D
chmod 600 /etc/postfix/sasl_passwd
postmap /etc/postfix/sasl_passwd
chmod 600 /etc/postfix/sasl_passwd.db
```

## main.cf

```sh
postconf -e 'inet_interfaces = loopback-only'
postconf -e 'mynetworks = localhost'
postconf -e 'smtpd_client_restrictions = permit_mynetworks, reject'
postconf -e 'smtpd_relay_restrictions = permit_mynetworks, reject_unauth_destination'
postconf -e 'smtpd_sasl_auth_enable = no'
postconf -e 'myhostname = www.strategyboard.net'
postconf -e 'inet_protocols = ipv4'
postconf -e 'relayhost = [smtp-relay.brevo.com]:587'
postconf -e 'smtp_sasl_auth_enable = yes'
postconf -e 'smtp_sasl_password_maps = hash:/etc/postfix/sasl_passwd'
postconf -e 'smtp_sasl_security_options = noanonymous'
postconf -e 'smtp_tls_security_level = require'
postconf -e 'smtp_tls_wrappermode = no'
postconf -e 'smtp_tls_cafile = /etc/ssl/certs/ca-certificates.crt'
postconf -e 'daemon_chrooted = no'
postfix check && systemctl enable --now postfix
```

| Key | Why |
| --- | --- |
| `inet_interfaces = loopback-only`, `mynetworks = localhost`, the two `smtpd_*_restrictions` | `:25` answers on loopback only, and only loopback may submit. No open relay: a public listener with no AUTH is the mistake this block avoids |
| `smtp_tls_security_level = require` | credentials travel only on an encrypted hop |
| `smtp_tls_wrappermode = no` | 587 is STARTTLS. Set it to `yes` if the relay port becomes 465 (implicit TLS) |
| `inet_protocols = ipv4` | Brevo notes IPv6 relay problems; one protocol keeps the failure readable |
| `myhostname = www.strategyboard.net` | the EHELO name the relay sees |
| `daemon_chrooted = no` | Debian chroots the Postfix daemons, so a `hash:` file under `/etc/postfix` can be invisible inside the chroot. The alternative is re-running `postfix-chroot-update` after every `postmap`; un-chrooting is the one that cannot be forgotten |

Optional belt-and-braces, if an old config still names `root@strategyboard.net`:

```sh
printf 'root@strategyboard.net noreply@strategyboard.net\n' > /etc/postfix/generic
chmod 600 /etc/postfix/generic && postmap /etc/postfix/generic
postconf -e 'smtp_generic_maps = hash:/etc/postfix/generic'
```

Expected `postconf -n` result — diff it, don't eyeball it:

```
daemon_chrooted = no
inet_interfaces = loopback-only
inet_protocols = ipv4
myhostname = www.strategyboard.net
mynetworks = localhost
relayhost = [smtp-relay.brevo.com]:587
smtp_sasl_auth_enable = yes
smtp_sasl_password_maps = hash:/etc/postfix/sasl_passwd
smtp_sasl_security_options = noanonymous
smtp_tls_cafile = /etc/ssl/certs/ca-certificates.crt
smtp_tls_security_level = require
smtp_tls_wrappermode = no
smtpd_client_restrictions = permit_mynetworks, reject
smtpd_relay_restrictions = permit_mynetworks, reject_unauth_destination
smtpd_sasl_auth_enable = no
```

## The app's keys

`/etc/strategyboard.conf`:

```
mail.smtp=localhost:25
mail.from=noreply@strategyboard.net
mail.from.name=Strategy Board Notifier
mail.replyTo.name=Do not reply
```

Dev and staging keep `mail.smtp=mock` (and `%test.mail.smtp=mock`), so `make staging`, the nginx gate and the
suites stay in-memory and never touch the network. Then `systemctl restart strategyboard`.

## Verification, in order

1. `postfix check` — nothing.
2. `postconf -n` diffed against the block above.
3. `ss -ltnp | grep ':25 '` — one line, `127.0.0.1:25` (and `::1`), never `0.0.0.0:25`.
4. A loopback submission with the stdlib, no AUTH:
   ```sh
   python3 <<'EOF'
   import smtplib
   s = smtplib.SMTP('localhost', 25)
   s.sendmail('noreply@strategyboard.net', ['you@example.com'], 'Subject: probe\n\nok')
   EOF
   ```
   Then `postqueue -p` is empty, `journalctl -t postfix` shows the relay to `[smtp-relay.brevo.com]:587`, and
   the message appears on Brevo's *Logs* page. Debian's base image ships rsyslog, so `/var/log/mail.log` works
   too; journald answers either way.
5. The app's own path, over plain http to `:8080` so gorilla/csrf's TLS rule does not apply:
   `curl -X POST -d 'email=probe@example.com' http://localhost:8080/forgottenPassword` — the flash must read
   `A new password has been sent to you !` (`src/controllers/users.go:252`), which is what `Send` returning nil
   produces. **Use a throwaway account**: that action resets the user's password.
6. The failure path: `postconf -e 'relayhost = [smtp-relay.brevo.com]:25'`, repeat step 4 or 5, and the app must
   flash `Oops ... (the email cannot be sent)` (`users.go:259`) while the message sits in `postqueue -p` retrying.
   Restore the relayhost and `postfix flush`.
7. Persistence: `systemctl restart postfix`, then step 4 again.

## Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| `fatal: no relay hosts defined` | `relayhost` empty | the `postconf` block |
| `No SASL mechanism was accepted` | TLS not established, or the relay offers no AUTH at that port | `smtp_tls_security_level = require`; correct port, `wrappermode = yes` for 465 |
| `550 ... sender not verified` | `noreply@strategyboard.net` not created/authenticated at Brevo | steps 2 and 3 of *Before* |
| `warning: cannot open /etc/postfix/sasl_passwd.db` | the chroot does not carry the file | `daemon_chrooted = no`, or `postfix-chroot-update` |
| exim4 still answers `:25` | postfix install did not purge it | `dpkg -l 'exim4*'`, then stop and disable exim4 and re-check the listener |
| `connection refused` to 587 | an egress rule, not OVH's port 25 block | `nc -z -w5 smtp-relay.brevo.com 587` |
| Mail arrives in spam | DKIM missing or still propagating | the Gandi records; check with `dig TXT` and Brevo's domain status |
| App flashes `Oops` with an empty queue | the listener refused the submission, not the relay | the `smtpd_*_restrictions` and `mynetworks` |

## Rollback

`mail.smtp=mock` in `/etc/strategyboard.conf` and restart — the binary stops touching SMTP entirely, and the
gates were never affected. To remove Postfix: `apt-get remove postfix` (exim4 returns as Debian's MTA), and
`shred -u /etc/postfix/sasl_passwd /etc/postfix/sasl_passwd.db` when the SMTP key rotates.
