# Counter Service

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

## Configuration

| Environment Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8080` | Port (or `:port`) the HTTP server listens on |
| `REDIS_ADDR` | `localhost:6379` | Redis server address (`host:port`) |

## API Endpoints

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
