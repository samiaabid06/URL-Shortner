# tiny-url — URL Shortener & QR Code Generator

<p align="center">
  <img src="web/static/img/favicon.svg" width="88" alt="tiny-url logo">
</p>

<h1 align="center">tiny-url</h1>

<p align="center">
  <strong>Short links. Instant QR codes. Simple link management.</strong>
</p>

<p align="center">
  <a href="https://url-shortner-two-mauve.vercel.app/">Live Application</a> ·
  <a href="https://github.com/samiaabid06/URL-Shortner">Source Code</a>
</p>

---

## Overview

**tiny-url** is a lightweight URL shortening and QR code platform built with Go. It transforms long URLs into compact, shareable links and generates downloadable QR codes.

Users can shorten links without creating an account. Email-based authentication unlocks additional capabilities, including custom aliases, click tracking and a personal dashboard for managing links.

The application uses a single Go backend with an embedded frontend, keeping deployment straightforward and eliminating the need for a separate frontend build process.

**Live Demo:** https://url-shortner-two-mauve.vercel.app/

## Features

- **URL Shortening:** Convert long URLs into compact links using randomly generated seven-character codes.
- **Custom Aliases:** Create personalized short URLs after signing in.
- **QR Code Generation:** Generate, preview, copy and download QR codes as PNG images.
- **Link Dashboard:** Manage links, search, copy URLs, generate QR codes and delete links.
- **Click Tracking:** Track redirect requests for individual short links.
- **Passwordless Authentication:** Secure email-based sign-in using one-time verification codes.
- **Duplicate Detection:** Reuse existing short links when the same destination is submitted again.
- **URL Validation:** Accept only HTTP and HTTPS destinations pointing to public hosts.
- **Flexible Database Support:** SQLite for local development and PostgreSQL for hosted deployments.

## Technology Stack

| Layer | Technology |
|---|---|
| Backend | Go |
| HTTP Server | Go `net/http` |
| Database | SQLite, PostgreSQL |
| PostgreSQL Driver | pgx |
| Frontend | HTML, CSS, JavaScript |
| QR Generation | go-qrcode |
| Authentication | Email OTP, secure session cookies |
| Email Delivery | SMTP |
| Deployment | Vercel |
| Hosted Database | Neon PostgreSQL |

## Application Architecture

```mermaid
flowchart TD
    A[User / Browser] --> B[Embedded Web Interface]
    B --> C[Go HTTP Server]

    C --> D[URL Shortening]
    C --> E[QR Code Generator]
    C --> F[Authentication]
    C --> G[Link Dashboard]
    C --> H[Redirect Handler]

    D --> I[Database Layer]
    F --> J[SMTP Email Provider]
    G --> I
    H --> I
    E --> K[PNG QR Output]

    I --> L[(SQLite / PostgreSQL)]
    J --> M[Email OTP]
```

### How It Works

1. **URL Submission:** The user submits a destination URL through the web interface.
2. **Validation:** The backend validates the URL scheme and destination before processing it.
3. **Code Generation:** A cryptographically secure random code is generated for the shortened URL.
4. **Database Storage:** The original URL and generated code are stored in the database, with uniqueness constraints preventing duplicate codes.
5. **Redirection:** When someone opens a short link, the server retrieves the destination, increments its click count and responds with an HTTP 302 redirect.
6. **QR Generation:** The QR module converts a URL into a PNG image that users can preview or download.
7. **Authentication:** Users can request a six-digit email verification code to access personalized link management features.

## Authentication and Security

tiny-url uses passwordless email authentication instead of traditional passwords.

- Six-digit one-time verification codes.
- Verification codes expire after 10 minutes.
- Maximum five verification attempts per challenge.
- Codes are stored as keyed hashes.
- Session tokens are stored as SHA-256 hashes.
- Authentication sessions use HTTP-only cookies.
- Sessions remain valid for up to 30 days.
- Rate limiting protects link creation, QR generation and authentication endpoints.
- URL validation restricts destinations to HTTP and HTTPS public hosts.

## Database Design

The application supports two database configurations:

| Database | Purpose |
|---|---|
| SQLite | Local development |
| PostgreSQL | Production deployment |

Database migrations are embedded in the application and applied automatically during startup.

PostgreSQL is used in the Vercel deployment because serverless file systems are not suitable for persistent SQLite storage.

## Project Structure

```text
URL-Shortner/
│
├── main.go
├── go.mod
├── go.sum
├── vercel.json
├── .env.example
│
├── internal/
│   ├── config/       # Configuration and environment loading
│   ├── links/        # URL validation and code generation
│   ├── mail/         # SMTP and development email sender
│   ├── qr/           # QR code generation
│   ├── server/       # HTTP routes and API handlers
│   └── store/        # Database operations and migrations
│
└── web/
    ├── *.html
    └── static/
        ├── css/
        ├── js/
        ├── fonts/
        └── img/
```

## Getting Started

### Prerequisites

- Go 1.24 or newer (the Go toolchain specified in `go.mod` is used).
- Git.

### Installation

```bash
git clone https://github.com/samiaabid06/URL-Shortner.git

cd URL-Shortner

go run .
```

Open the application:

```text
http://localhost:3000
```

The application creates its local SQLite database automatically.

### Local Email Authentication

Without SMTP configuration, development mode prints verification codes in the terminal. Copy the six-digit code into the sign-in page.

For production, configure a working SMTP provider.

## Environment Configuration

Create a `.env` file using `.env.example` as a reference.

| Variable | Description |
|---|---|
| `APP_ENV` | Application environment |
| `PORT` | Server port (default: 3000) |
| `HOST` | Server listening address |
| `BASE_URL` | Public application URL |
| `DATABASE_URL` | SQLite path or PostgreSQL connection string |
| `APP_SECRET` | Secret used for authentication code hashing |
| `SMTP_HOST` | SMTP server hostname |
| `SMTP_PORT` | SMTP server port |
| `SMTP_USERNAME` | SMTP authentication username |
| `SMTP_PASSWORD` | SMTP authentication password/key |
| `SMTP_FROM` | Verified sender email address |
| `TRUST_PROXY` | Whether to trust forwarded client IP headers |
| `ALLOWED_ORIGINS` | Additional permitted request origins |

**Production requirements:**
- Use PostgreSQL on Vercel.
- Set a persistent `APP_SECRET` of at least 32 characters.
- Configure valid SMTP credentials and a verified sender address.
- Never commit `.env` files, database credentials or SMTP keys.

## API Reference

All API requests and responses use JSON unless otherwise specified.

| Method | Endpoint | Description | Authentication |
|---|---|---|---|
| POST | `/api/shorten` | Create a shortened URL | Only for custom aliases |
| GET | `/{code}` | Redirect to the original URL | No |
| POST | `/api/qr` | Generate a QR code PNG | No |
| POST | `/api/auth/email` | Request an email verification code | No |
| POST | `/api/auth/verify` | Verify the OTP and sign in | No |
| POST | `/api/auth/logout` | End the current session | No |
| GET | `/api/me` | Retrieve authentication status | No |
| GET | `/api/links` | Retrieve the user's links | Yes |
| DELETE | `/api/links/{id}` | Delete a managed link | Yes |
| GET | `/healthz` | Check application and database health | No |

### Example: Shorten a URL

**Request**

```bash
curl -X POST http://localhost:3000/api/shorten \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com/a/very/long/path"}'
```

**Example response**

```json
{
  "id": "5b1f...",
  "code": "x7Kp2mQ",
  "original_url": "https://example.com/a/very/long/path",
  "short_url": "http://localhost:3000/x7Kp2mQ",
  "custom": false,
  "clicks": 0,
  "creation_date": "2026-12-24T09:00:00Z"
}
```

## QR Code Generation

The QR module generates PNG images for submitted URLs and shortened links.

- Downloadable PNG output.
- QR preview in the interface.
- Copy functionality.
- Configurable output size from 256 to 2048 pixels.
- Medium error correction.
- Quiet-zone support for reliable scanning.

Using a shortened URL in a QR code can make the resulting code more compact.

## Running Tests

Run static analysis:

```bash
go vet ./...
```

Run the test suite:

```bash
go test ./...
```

Build the application:

```bash
go build -o URL-Shortner.exe .
```

The project includes tests for core application packages, database-backed server functionality, URL handling, QR generation and email delivery.

## Deployment

### Production Deployment

The application is deployed on Vercel with Neon PostgreSQL for persistent database storage.

**Live Application:**  
https://url-shortner-two-mauve.vercel.app/

Deployment configuration:

- **Hosting:** Vercel
- **Backend:** Go
- **Database:** Neon PostgreSQL
- **Email Delivery:** Brevo SMTP
- **Environment Variables:** Configured through Vercel project settings

Required production environment variables include:

```text
DATABASE_URL
APP_SECRET
SMTP_HOST
SMTP_PORT
SMTP_USERNAME
SMTP_PASSWORD
SMTP_FROM
```

Keep all credentials private and configure them through the hosting provider's environment settings.

## Known Limitations

- Click counts include redirected GET requests, including automated bot requests.
- Visitor-level analytics and geographic tracking are not implemented.
- Rate limits are maintained in application memory and are therefore instance-specific.
- Links created without signing in cannot be managed through a user dashboard.
- Destinations are not currently checked against an external malicious-URL database.

## Future Enhancements

- Link expiration and scheduled deletion.
- Click analytics over time.
- Destination editing.
- Advanced QR customization.
- External malicious-link detection.
- Improved analytics and link performance insights.

## Author

**Samia Abid**

- GitHub: [@samiaabid06](https://github.com/samiaabid06)
- Project Repository: [URL-Shortner](https://github.com/samiaabid06/URL-Shortner)
- Live Application: [tiny-url](https://url-shortner-two-mauve.vercel.app/)

## License

This project is licensed under the MIT License. See the `LICENSE` file for details.
