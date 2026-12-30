# iMail

> This file describes the current `main`. A release keeps the documentation it
> shipped with (`git show <tag>:DOCS.md`).

[![Website](https://img.shields.io/badge/website-noelbennettz.github.io%2Fimail-4f8dff)](https://noelbennettz.github.io/imail/)
[![Docker](https://img.shields.io/badge/Docker-compose-2496ED?logo=docker&logoColor=white)](docker-compose.yml)
[![Container image](https://img.shields.io/badge/ghcr.io-imail-blue?logo=github)](https://github.com/noelbennettz/imail/pkgs/container/imail)
[![License](https://img.shields.io/badge/License-AGPL--3.0-blue)](LICENSE)

iMail is a mail server for one or more domains you control. One Go binary
serves SMTP, submission, SMTPS, IMAPS, POP3 and POP3S, a Material 3 web mailbox
and an administration console; the Vue client is embedded, so a deployment
needs no separate web server, PHP runtime, front-end runtime or external asset
CDN.

Configuration, the database, the DKIM key and the TLS certificates all live in
one `config/` directory, so a backup is a directory copy. SQLite is the
default; MySQL and PostgreSQL are supported for larger deployments.

iMail is licensed under AGPL-3.0. **Status: beta.** Incompatible changes
between versions are possible; back up `config/` before you upgrade. A `v*`
tag produces a signed, attested release; the `cosign verify` commands are in
[Releases, signatures and SBOMs](DOCS.md#releases-signatures-and-sboms).

## Requirements

- Docker with Compose, or Go 1.24 or newer to build the binary yourself.
- A public IPv4 and/or IPv6 address.
- A domain whose DNS you control.
- Inbound TCP **25, 80, 110, 443, 465, 587, 993 and 995** reachable from the
  internet, or at least the ports your clients use.
- Outbound TCP 25 for delivery to other mail servers, or a relay.
- Port 80 for ACME HTTP-01, unless you use DNS-01 or upload a certificate.

Mail from other servers always arrives on port 25: an MX record carries no
port, so a listener on another port serves only the clients you configure
yourself. Many VPS and residential providers block port 25 in one direction or
both. With inbound 25 blocked, put a relay or a second host on 25 in front; with
outbound 25 blocked, delivery to other servers fails until you add a relay. Your
own users can submit on 587 either way.

## Quick start

The published image needs no build:

```bash
mkdir -p config
docker compose -f docker-compose.ghcr.yml pull
docker compose -f docker-compose.ghcr.yml up -d
docker compose -f docker-compose.ghcr.yml logs -f imail
```

To build from this checkout instead: this compiles the frontend and the
binary, stays silent for several minutes, and needs more memory than a 1 GB VPS
comfortably has:

```bash
git clone https://github.com/noelbennettz/imail.git
cd imail
mkdir -p config
docker compose up -d --build
docker compose logs -f imail
```

Open `http://<server-ip>/` and complete the setup wizard. The first screen asks
for the setup token: a 24-character string the server prints at startup. Read it
with `docker compose logs imail`, or `docker logs imail` for a `docker run`
deployment. The token lives in memory, is never written to `config/`, and is
discarded when setup finishes.

The wizard exists only until the first successful setup, and it is served over
plain HTTP because TLS is configured at the end, so the administrator password
crosses the network unencrypted. Finish it over an SSH tunnel, a VPN or the
machine's console. The token stops a stranger from completing setup first; it
encrypts nothing.

Check that it came up:

- `docker compose ps` shows `Up … (healthy)` after the 45-second start period.
- `curl -s http://127.0.0.1/api/ping` returns
  `{"errorNo":0,"errorMsg":"","data":"pong"}`.
- The browser shows the setup wizard, or the login page once setup is finished.

To remove the deployment, run `docker compose down`: it removes the container
and keeps `./config`. `docker compose down -v` also removes named volumes, which
the shipped files do not use. [DOCS.md](DOCS.md#removing-it) lists what each
command deletes, including for a `docker run` deployment.

## Security

Report a vulnerability through GitHub's private reporting: **Security** →
**Report a vulnerability** on <https://github.com/noelbennettz/imail>. If that
form is unavailable, open an issue titled `Security contact request` that says
nothing about the technical details. [SECURITY.md](SECURITY.md) lists the
supported versions, what is in and out of scope, and what to expect. The
[security notes in DOCS.md](DOCS.md#security-notes) describe the behaviour you
can check against the code.

## Documentation

| File | Contents |
| --- | --- |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Development setup, tests, and the sign-off every commit needs (DCO). |
| [SECURITY.md](SECURITY.md) | Supported versions, how to report a vulnerability, and what is in scope. |
| [DOCS.md](DOCS.md) | Features, installation detail, DNS records, ports and TLS, delivery and retries, mailbox and administration, certificates, configuration reference, operations, backups, security notes, troubleshooting, development. |
| [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) | Licence of every vendored Go module, front-end package, copied source file and container system package. |
| [Project site](https://noelbennettz.github.io/imail/) | English page for end users and operators, hosted in the [`noelbennettz.github.io`](https://github.com/noelbennettz/noelbennettz.github.io) repository under `docs/imail/` |
| [docker-compose.example.yml](docker-compose.example.yml) | Every compose port, volume and variable, commented in place. |

## Contributing

Contributions are welcome: [CONTRIBUTING.md](CONTRIBUTING.md) covers the build,
the tests and the `Signed-off-by` line every commit needs under the
[Developer Certificate of Origin](https://developercertificate.org/).

## Licence

iMail is licensed under the GNU Affero General Public License v3.0; see
[LICENSE](LICENSE). Because iMail is a network service, section 13 applies: the
login page and the sidebar link to the source, and every release builds from
this public repository, so anyone using the web interface is offered the source
of the version they run. Point that link at your own source if you run a
modified iMail. Vendored components keep their own licences, listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md); the published image ships both
that file and LICENSE under `/usr/share/doc/imail/`.
