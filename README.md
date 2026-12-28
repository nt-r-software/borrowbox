# BorrowBox

A small web application to keep track of the things you lend: what, to whom, and when it should come back.

![Dashboard with lent, due and returned items](docs/dashboard.png)

Version 0.1 lets you:

- register items and lend them with a return date;
- see a dashboard of items that are lent, due back and returned;
- mark items as returned and browse past loans;
- open **How it works**, a visual walkthrough of the architecture that quotes the real code.

The interface is in Spanish. Code, API and documentation are in English.

## Getting started

### With Go (1.27 or later)

```bash
go run ./cmd/borrowbox
```

Open <http://127.0.0.1:8080>. No C compiler, Node.js or database server is needed.

### With Docker

```bash
docker build -t borrowbox:0.1 .
```

```bash
docker run --rm -p 127.0.0.1:8080:8080 -v borrowbox-data:/data -e TZ=Europe/Madrid borrowbox:0.1
```

Data lives in the `borrowbox-data` volume. `TZ` decides when "today" starts; the container uses UTC without it.

### Options

| Flag | Default | Purpose |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on (`0.0.0.0:8080` in the Docker image) |
| `-db` | `borrowbox.db` | SQLite file (`/data/borrowbox.db` in the Docker image) |
| `-seed` | `true` | Load fictional data if there are no items yet |

To start with an empty application, pass `-seed=false` until you have added your first item. To go back to the sample data, stop the application and start it with a new `-db` path.

> [!WARNING]
> BorrowBox has no login. Anyone who can reach the port can read and change the data, so do not expose it to the internet as it is.

## Tests

```bash
go test ./...
```

They cover the lending rules, the SQL (including simultaneous attempts to lend one item), the HTTP API from request to database, and that the code quoted in *How it works* still matches the source. There are no automated browser tests.

## API

| Method and path | Purpose |
| --- | --- |
| `GET /api/items` | List items, each with its pending loan if any |
| `POST /api/items` | Register an item |
| `GET /api/loans?status=pending` | List loans: `pending`, `returned` or `all` (default) |
| `POST /api/loans` | Lend an item, starting today |
| `POST /api/loans/{id}/return` | Mark a loan as returned today |
| `GET /healthz` | Check that the server is responding |

The full contract is in [`openapi.yaml`](internal/httpapi/openapi.yaml), also served at `/api/openapi.yaml`.

```bash
curl -X POST http://127.0.0.1:8080/api/items \
  -H 'Content-Type: application/json' \
  -d '{"name": "Cordless drill"}'
```

Errors share one shape. `fields` appears only when validation fails:

```json
{
  "error": {
    "code": "validation_failed",
    "message": "Some fields are not valid.",
    "fields": { "due_on": "in_past" }
  }
}
```

In the API, `pending` means *not returned yet*. The dashboard splits those loans in two: **Prestados** (still within the deadline) and **Pendientes de devolución** (due today or overdue).

## Code layout

```text
cmd/borrowbox      Start-up: flags, wiring, graceful shutdown
internal/lending   Business rules and validation; no HTTP, no SQL
internal/sqlite    Schema, queries and sample data
internal/httpapi   JSON API and OpenAPI contract
internal/web       Browser interface, embedded in the binary
```

`httpapi` calls `lending`, which defines the `Repository` interface that `sqlite` implements. The rules can therefore be tested without a database or a server.

## Technical decisions

- **Standard library HTTP server.** `net/http` routes by method and path parameters, so a framework would add little.
- **SQLite with a pure Go driver** (`modernc.org/sqlite`, the only direct dependency). It gives a static binary and a minimal image, and is usually somewhat slower than the C driver.
- **One pending loan per item, enforced by the database.** A partial unique index holds even when two requests arrive together; checking first and inserting later would not.
- **State is derived, not stored.** Whether a loan is pending or overdue follows from its dates, so it cannot become inconsistent.
- **Dates are calendar days.** They are stored as `YYYY-MM-DD` text, which sorts correctly. The server's time zone defines today.
- **Validation lives on the server.** It returns stable codes per field, and the interface translates them.
- **No front-end framework or build step.** Plain HTML, CSS and JavaScript are enough for four screens.
- **Basic protection without a login.** The server listens on localhost by default, rejects cross-site browser writes and sends a strict Content Security Policy.

## Known limits

Items cannot be edited or deleted, returns cannot be undone, and the schema has no migration tool yet. The first release that changes the schema will need one.

## License

[MIT](LICENSE)
