# Quipu

A lightweight HTTP counter service written in Go, backed by Redis. Supports tracking counts (such as page views, events, and API hits) partitioned by domain and key.

## Requirements

- Go 1.27.1+
- Redis (running locally on `localhost:6379`)

## Running

Start the server:

```bash
go run main.go
```

The server listens on `http://localhost:8080` by default.

Or run both Quipu and Redis with Docker Compose:

```bash
docker compose up --build
```

## Configuration

Quipu automatically loads variables from a local `.env` file on startup (copy `.env.example` to `.env`). Already-set environment variables always take precedence over `.env`, so Docker and hosting secrets work unchanged.

There are **no default values** — the server exits on startup if required variables are missing or invalid.

| Environment Variable | Required | Description |
| --- | --- | --- |
| `PORT` | Yes | Port (or `:port`) the HTTP server listens on |
| `REDIS_URL` | Either `REDIS_URL`… | Full Redis URL (e.g. `redis://:pass@host:6379/0`); overrides `REDIS_ADDR`, `REDIS_PASSWORD`, `REDIS_DB` |
| `REDIS_ADDR` | …or all three | Redis server address (`host:port`) |
| `REDIS_PASSWORD` | …or all three | Redis password (may be empty `""` if Redis has no auth) |
| `REDIS_DB` | …or all three | Redis database index (non-negative integer) |
| `CORS_ALLOWED_ORIGINS` | Yes | `*` or comma-separated list of allowed origins (e.g. `https://myblog.com,https://app.example.com`) |

## Identifier Rules

Both `domain` and `key` must be `1-128` characters containing only letters, digits, `.`, `_`, or `-` (colons, spaces, and control characters are rejected with `400 Bad Request`).

## API Endpoints

### 0. Health Check (`GET`)
Checks Redis connectivity for container/load-balancer readiness.

```bash
curl http://localhost:8080/healthz
```

**Response (200 OK)**:
```json
{
  "status": "ok"
}
```

*Returns `503 Service Unavailable` if Redis cannot be reached.*

---

### 1. Create a Counter (`POST`)
Initializes a new counter starting at `0` and returns its metadata including a generated private `authKey`.

- **JSON Body**:
  ```bash
  curl -X POST http://localhost:8080/create \
    -H "Content-Type: application/json" \
    -d '{"domain": "myblog.com", "key": "views"}'
  ```
- **Path Parameter**:
  ```bash
  curl -X POST http://localhost:8080/create/myblog.com/views
  ```
- **Default Domain**:
  ```bash
  curl -X POST http://localhost:8080/create/views
  ```

**Response (201 Created)**:
```json
{
  "domain": "myblog.com",
  "key": "views",
  "value": 0,
  "authKey": "8b08709ec543f0aa7fce2c2b6be008c2"
}
```

*Note: Returns `400 Bad Request` on malformed JSON or missing key, `405 Method Not Allowed` for non-`POST` requests, and `409 Conflict` if the counter already exists.*

---

### 2. Increment a Counter (`GET` or `POST`)
Atomically increments the counter value by 1 and returns the updated count.

- **With Domain**:
  ```bash
  curl http://localhost:8080/count/myblog.com/views
  ```
- **Default Domain**:
  ```bash
  curl http://localhost:8080/count/views
  ```

**Response (200 OK)**:
```json
{
  "domain": "myblog.com",
  "key": "views",
  "value": 1
}
```

*Note: Returns `404 Not Found` if the counter has not been created yet.*

---

### 3. Read Counter Value (`GET`)
Retrieves the counter without incrementing it.

- **With Domain**:
  ```bash
  curl http://localhost:8080/get/myblog.com/views
  ```
- **Default Domain**:
  ```bash
  curl http://localhost:8080/get/views
  ```

**Response (200 OK)**:
```json
{
  "domain": "myblog.com",
  "key": "views",
  "value": 1
}
```

---

### 4. Reset a Counter (`POST`)
Resets a counter's value back to `0`. Requires the private `authKey` returned at creation time via `X-Auth-Key` or `Authorization: Bearer <authKey>`.

- **With Domain**:
  ```bash
  curl -X POST http://localhost:8080/reset/myblog.com/views \
    -H "X-Auth-Key: <authKey>"
  ```
- **Default Domain**:
  ```bash
  curl -X POST http://localhost:8080/reset/views \
    -H "Authorization: Bearer <authKey>"
  ```

**Response (200 OK)**:
```json
{
  "domain": "myblog.com",
  "key": "views",
  "value": 0
}
```

*Note: Returns `401 Unauthorized` if no auth key is provided, `403 Forbidden` if it does not match, and `404 Not Found` if the counter does not exist.*

---

### 5. Delete a Counter (`DELETE`)
Deletes a counter from Redis. Requires the private `authKey` via `X-Auth-Key` or `Authorization: Bearer <authKey>`.

- **With Domain**:
  ```bash
  curl -X DELETE http://localhost:8080/delete/myblog.com/views \
    -H "X-Auth-Key: <authKey>"
  ```
- **Default Domain**:
  ```bash
  curl -X DELETE http://localhost:8080/delete/views \
    -H "Authorization: Bearer <authKey>"
  ```

**Response (200 OK)**:
```json
{
  "deleted": true
}
```

*Note: Returns `401 Unauthorized` if no auth key is provided, `403 Forbidden` if it does not match, and `404 Not Found` if the counter does not exist.*

---

## Running Tests

Run the full test suite (including Redis integration tests):

```bash
go test -count=1 -v ./...
```
