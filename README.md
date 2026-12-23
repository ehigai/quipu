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

The server listens on `http://localhost:8080`.

## API Endpoints

### 1. Create a Counter
Initializes a new counter starting at `0` and returns its metadata including a generated private `authKey`.

- **JSON Body**:
  ```bash
  curl -X POST http://localhost:8080/create \
    -H "Content-Type: application/json" \
    -d '{"domain": "myblog.com", "key": "views"}'
  ```
- **Path Parameter**:
  ```bash
  curl http://localhost:8080/create/myblog.com/views
  ```
- **Default Domain**:
  ```bash
  curl http://localhost:8080/create/views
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

*Note: Returns `409 Conflict` if the counter already exists.*

---

### 2. Increment a Counter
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

### 3. Read Counter Value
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

## Running Tests

Run the full test suite (including Redis integration tests):

```bash
go test -count=1 -v ./...
```
