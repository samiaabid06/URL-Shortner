<p align="center"><img src="web/static/img/favicon.svg" width="88" alt="tiny-url logo"></p>

<h1 align="center">tiny-url</h1>

<p align="center">Shorten links, make QR codes, and keep track of both. One Go binary, no paid services.</p>

---

tiny-url turns long web addresses into short ones and into QR codes you can download. Anyone can shorten a link without an account. People who sign in with their email also get custom endings, click counts and a dashboard for managing their links.

The backend is Go, and the website is embedded in the same binary. There is no frontend build step, and local development needs nothing but Go.

## Features

- **URL shortening.** Random seven-character codes, or a custom ending such as `/spring-menu` for signed-in users.
- **QR codes.** PNG codes for any public URL or short link, with preview, download and copy.
- **Dashboard.** Search, copy, delete, make QR codes and see real click counts.
- **Email sign-in.** One-time codes instead of passwords.
- **Sensible duplicates.** Shortening the same URL twice returns the link you already have.
- **Safe destinations.** Only `http` and `https` links to public hosts are accepted.
- **Two databases, one codebase.** SQLite locally, PostgreSQL when hosted.

## Screenshots

<!-- Save real screenshots in docs/screenshots/ and uncomment these lines.
![Home page](docs/screenshots/home.png)
![QR generator](docs/screenshots/qr.png)
![Dashboard](docs/screenshots/dashboard.png)
-->

_Screenshots to be added: home page, QR generator, dashboard._

## Quick start

You need [Go](https://go.dev/dl/) 1.24 or newer. Go downloads the exact toolchain named in `go.mod` by itself.

```bash
git clone https://github.com/samiaabid06/URL-Shortner.git
cd URL-Shortner
go run .
```

Open <http://localhost:3000>. The database is created at `data/tiny-url.db`.

To sign in locally, enter any email address and copy the six-digit code from the terminal. No email is sent until you configure SMTP.

## Technology

| Part | Choice |
| --- | --- |
| Server | Go standard library (`net/http`, `log/slog`, `net/smtp`) |
| Database | SQLite through [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) (no C compiler needed), or PostgreSQL through [pgx](https://github.com/jackc/pgx) |
| QR codes | [go-qrcode](https://github.com/skip2/go-qrcode) for encoding, with our own PNG drawing |
| Frontend | HTML, CSS and JavaScript modules, embedded with `go:embed` |
| Fonts | Bricolage Grotesque and Figtree, self-hosted under the SIL Open Font License |

## Architecture

```mermaid
flowchart LR
    B[Browser] -->|pages, JSON API, short links| S
    subgraph Go binary
        S[server<br>routes, sessions, limits] --> L[links<br>URL rules, codes]
        S --> Q[qr<br>PNG drawing]
        S --> D[store<br>SQL, migrations]
        S --> M[mail<br>SMTP or console]
        W[web<br>embedded pages] --> S
    end
    D --> DB[(SQLite or PostgreSQL)]
    M --> E[SMTP provider]
```

### How it works

1. `POST /api/shorten` validates and normalizes the URL, then stores it with a code from a cryptographic random source. A unique constraint in the database guarantees that no two links share a code. On a collision the server draws again.
2. `GET /{code}` looks up the destination and adds one to its click count in a single SQL statement, then answers `302 Found`. The response is not cacheable, so repeat visits are counted.
3. Deleting a link erases its destination but keeps the code reserved, so nobody else can take over an address you have already shared.

Clicks count every `GET` request that is redirected, which includes bots. `HEAD` requests and browser prefetches are not counted. No visitor details are stored.

## Project structure

```text
main.go                    Entry point: config, database, server, shutdown
internal/
  config/                  Environment variables and .env loading
  links/                   URL validation, custom endings, code generation
  mail/                    SMTP delivery and the development console sender
  qr/                      QR code images
  server/                  Routes, API handlers, sign-in, rate limits, pages
  store/                   Queries for links, users, codes and sessions
    migrations/            SQL files, applied automatically at startup
web/
  *.html                   Home, sign-in, dashboard and 404 pages
  static/                  CSS, JavaScript, fonts and images
.env.example               Every setting, with comments
vercel.json                Tells Vercel this is a Go server
```

## Configuration

Settings come from environment variables. Locally you can put them in a `.env` file: copy `.env.example` to get started.

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_ENV` | `development`; `production` on Vercel and Render | Production refuses to start with unsafe settings |
| `PORT` | `3000` | Port to listen on |
| `HOST` | `127.0.0.1` in development, all interfaces in production | Address to listen on |
| `BASE_URL` | `http://localhost:PORT`; the project domain on Vercel | Public origin of short links. Required in production elsewhere |
| `DATABASE_URL` | `data/tiny-url.db` | SQLite path or `postgres://` URL. Vercel requires PostgreSQL |
| `APP_SECRET` | random at each start | Keys the hashes of sign-in codes. At least 32 characters. Required in production |
| `SMTP_HOST`, `SMTP_PORT` | none, `587` | Mail server. Port 465 uses TLS from the start, others use STARTTLS |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | none | Mail login |
| `SMTP_FROM` | none | Sender, such as `tiny-url <you@gmail.com>` |
| `TRUST_PROXY` | `false` | Read client addresses from `X-Forwarded-For`. Only for use behind your own proxy |
| `ALLOWED_ORIGINS` | none | Other sites that may call the shorten and QR endpoints |

### Database

Nothing needs to be set up by hand. The server creates the schema and applies new files from `internal/store/migrations` when it starts. The same SQL runs on both databases.

- **SQLite** suits local work and any single server with a persistent disk. Back up the file in `data/`.
- **PostgreSQL** suits hosts without a persistent disk. Pooled connection strings work.

### Email sign-in

1. The visitor enters an email address and receives a six-digit code.
2. The code works once, for 10 minutes, for up to five attempts, and only in the browser that requested it.
3. A correct code starts a 30-day session in an `HttpOnly` cookie. Signing out ends it on the server too.

Codes are stored as keyed hashes, and session tokens as SHA-256 hashes. Each address can request five codes per hour.

Any SMTP provider works. For Gmail:

1. Turn on 2-Step Verification for the Google account.
2. Create an app password at <https://myaccount.google.com/apppasswords>.
3. Set `SMTP_HOST=smtp.gmail.com`, `SMTP_PORT=587`, `SMTP_USERNAME` to your address, `SMTP_PASSWORD` to the app password, and `SMTP_FROM` to `tiny-url <your address>`.

Without SMTP settings:

- **In development** the code is printed in the terminal. This does not prove that anyone owns the address, so never run a public site this way.
- **In production** sign-in answers `503`. Shortening and QR codes keep working.

## Running

```bash
go run .                        # backend and frontend together
go build -o bin/ . && ./bin/URL-Shortner
```

The frontend has no server of its own. The pages in `web/` are compiled into the binary, so restart after editing them.

## API

Requests and responses are JSON unless noted. Errors look like `{"error": "message"}`.

| Method and path | Purpose | Sign-in |
| --- | --- | --- |
| `POST /api/shorten` | Create a link from `{"url", "alias"}`. `201` for a new link, `200` for an existing one | Only for `alias` |
| `GET /{code}` | Redirect to the destination | No |
| `POST /api/qr` | PNG for `{"url", "size"}`. `size` is 256 to 2048 pixels, 1024 by default | No |
| `POST /api/auth/email` | Send a code to `{"email"}`. Returns a `challenge_id` | No |
| `POST /api/auth/verify` | Sign in with `{"challenge_id", "code"}` | No |
| `POST /api/auth/logout` | Sign out | No |
| `GET /api/me` | `{"signed_in", "email"}` | No |
| `GET /api/links?q=&limit=&offset=` | Your links, newest first, with the total | Yes |
| `DELETE /api/links/{id}` | Delete one of your links | Yes |
| `GET /healthz` | Database health | No |

```bash
curl -X POST http://localhost:3000/api/shorten \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com/a/very/long/path"}'
```

```json
{
  "id": "5b1f…",
  "code": "x7Kp2mQ",
  "original_url": "https://example.com/a/very/long/path",
  "short_url": "http://localhost:3000/x7Kp2mQ",
  "custom": false,
  "clicks": 0,
  "creation_date": "2026-12-24T09:00:00Z"
}
```

The original `POST /shorten` and `GET /redirect/{code}` paths still work. `short_url` now holds the full address, and the bare code is in `code`.

Limits per client address: 30 links and 60 QR codes per minute, and 10 code requests and 30 code checks per 10 minutes.

### QR codes

Codes are black on white with the quiet zone that scanners need, and medium error correction. Every module is drawn at a whole number of pixels, which keeps codes for long URLs sharp enough to scan. For the smallest code, use a short link: scans then also appear in its click count.

## Testing

```bash
go vet ./...
go test ./...
```

The tests run the whole server against a temporary SQLite database. They read generated QR codes back with an independent decoder and deliver mail through a local SMTP server.

To run the same tests on PostgreSQL, point `TEST_DATABASE_URL` to an empty database you can throw away:

```bash
TEST_DATABASE_URL="postgres://user:password@localhost:5432/scratch" go test ./internal/server
```

## Deployment

### Vercel with Neon (free plans)

Vercel runs the server directly from `main.go`. Its file system is temporary, so the data goes to a PostgreSQL database such as [Neon](https://neon.com).

1. Create a Neon project and copy its pooled connection string.
2. Import the GitHub repository in Vercel. `vercel.json` selects the Go preset.
3. Add `DATABASE_URL`, `APP_SECRET` and the `SMTP_*` variables in the project settings.
4. Deploy, then open `/healthz`. It should answer `{"status":"ok"}`.
5. If you add your own domain, set `BASE_URL` to it and deploy again.

Vercel's Go runtime is in beta, and its free plan is for personal, non-commercial use.

### Any other server

Build the binary, set `APP_ENV=production`, `BASE_URL` and `APP_SECRET`, and run it behind an HTTPS proxy with `TRUST_PROXY=true`. SQLite is fine if the disk is persistent. Some free hosts, including Render's free web services, block SMTP ports, which stops sign-in emails.

## Known limitations

- Rate limits are kept in memory, so each server instance counts separately. The limits on sign-in codes per address and attempts per code are in the database and always hold.
- Destinations are not checked against a list of known malicious sites.
- Links made while signed out can't be added to an account or deleted later.

## Future improvements

- Optional expiry dates for links
- Clicks over time
- Checking destinations against a malware list
- Editing a link's destination
- SVG downloads and colors for QR codes

## Author and license

Made by [Samia Abid](https://github.com/samiaabid06). Released under the MIT License.
