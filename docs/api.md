# API reference

Base URL when running locally: `http://localhost:8080`. Requests and responses are JSON. These are all the endpoints in [routes.go](../internal/routes/routes.go); there is no OpenAPI file.

| Method | Path | Token | Purpose |
| --- | --- | --- | --- |
| GET | [`/health`](#get-health) | | The process is running |
| GET | [`/ready`](#get-ready) | | The database is reachable too |
| GET | [`/api/v1/status`](#get-apiv1status) | | Start time and uptime |
| POST | [`/api/v1/auth/register`](#post-apiv1authregister) | | Create a user and their wallet |
| POST | [`/api/v1/auth/login`](#post-apiv1authlogin) | | Get an access token |
| GET | [`/api/v1/users/me`](#get-apiv1usersme) | Yes | Your profile |
| GET | [`/api/v1/wallet`](#get-apiv1wallet) | Yes | Your wallet |
| GET | [`/api/v1/wallet/balance`](#get-apiv1walletbalance) | Yes | Only your balance |
| POST | [`/api/v1/transfers`](#post-apiv1transfers) | Yes | Send money to another user |

## Conventions

**Envelope.** Successful responses have `data`, failed ones have `error`:

```json
{"success":true,"data":{"status":"ready"}}
{"success":false,"error":{"code":"NOT_FOUND","message":"resource not found"}}
```

Base your code on `code`. The wording of `message` may change.

**Authentication.** Send the token from login as `Authorization: Bearer <token>`. It lasts 15 minutes by default. After that you get `TOKEN_EXPIRED` and must log in again.

**Money.** Amounts are whole numbers of paise: `25050` means ₹250.50. `formatted` is for display only.

**Times** are UTC in RFC 3339 format.

**Limits.** Request bodies can be up to 1 MiB. Requests that take longer than 10 seconds return `TIMEOUT`.

**Common errors.** Each endpoint below lists its own errors. In addition:

| Applies to | Errors |
| --- | --- |
| Endpoints marked "Token: required" | 401 `UNAUTHORIZED`, 401 `TOKEN_EXPIRED` |
| Endpoints with a body | 400 `INVALID_REQUEST`, 413 `REQUEST_TOO_LARGE` |
| Everything under `/api/v1` except `/status` | 503 `TIMEOUT` |
| Any endpoint | 500 `INTERNAL_ERROR` |

## Endpoints

### GET /health

**Token:** none. **Body:** none. **Success:** 200.

Confirms that the process is running. It does not check the database, so use it to decide whether to restart the app.

```json
{"success":true,"data":{"status":"ok","service":"gopay","environment":"development"}}
```

### GET /ready

**Token:** none. **Body:** none. **Success:** 200. **Errors:** 503 `NOT_READY` while the database is unreachable.

Use it to decide whether to send traffic.

```json
{"success":true,"data":{"status":"ready"}}
```

### GET /api/v1/status

**Token:** none. **Body:** none. **Success:** 200.

Shows which service is running and since when.

```json
{"success":true,"data":{"service":"gopay","environment":"development","started_at":"2026-12-28T21:05:00.554214Z","uptime_seconds":1}}
```

### POST /api/v1/auth/register

**Token:** none. **Success:** 201. **Errors:** 400 `VALIDATION_ERROR`, 409 `EMAIL_TAKEN`.

Creates a user.

| Field | Rules |
| --- | --- |
| `email` | A valid address, up to 254 bytes. Upper and lower case are treated the same |
| `full_name` | 1 to 100 characters |
| `password` | At least 12 characters and at most 72 bytes |

```sh
curl http://localhost:8080/api/v1/auth/register \
  -d '{"email":"asha@example.com","full_name":"Asha Rao","password":"correct horse battery"}'
```

`201 Created`. The user also gets an empty INR wallet.

```json
{"success":true,"data":{"id":"6dde5928-7c50-4fcd-b5f5-6dc79f6bcf27","email":"asha@example.com","full_name":"Asha Rao","created_at":"2026-12-28T21:05:02.465769Z"}}
```

### POST /api/v1/auth/login

**Token:** none. **Success:** 200. **Errors:** 401 `INVALID_CREDENTIALS`, for both an unknown email and a wrong password.

Returns an access token. Both fields, `email` and `password`, are required.

```sh
curl http://localhost:8080/api/v1/auth/login \
  -d '{"email":"asha@example.com","password":"correct horse battery"}'
```

`200 OK`. `expires_in` is in seconds.

```json
{"success":true,"data":{"access_token":"eyJhbGciOiJIUzI1NiIs...","token_type":"Bearer","expires_in":900}}
```

### GET /api/v1/users/me

**Token:** required. **Headers:** `Authorization`. **Body:** none. **Success:** 200.

Returns your profile.

```json
{"success":true,"data":{"id":"6dde5928-7c50-4fcd-b5f5-6dc79f6bcf27","email":"asha@example.com","full_name":"Asha Rao","created_at":"2026-12-28T21:05:02.465769Z"}}
```

### GET /api/v1/wallet

**Token:** required. **Headers:** `Authorization`. **Body:** none. **Success:** 200. **Errors:** 404 `WALLET_NOT_FOUND`.

Returns your INR wallet, always from the database.

```json
{"success":true,"data":{"id":"a2ea008d-5814-4dbd-9fbe-738aba5801cc","balance":{"amount":100000,"currency":"INR","formatted":"1000.00"},"created_at":"2026-12-28T21:05:02.465769Z","updated_at":"2026-12-28T21:05:02.860842Z"}}
```

### GET /api/v1/wallet/balance

**Token:** required. **Headers:** `Authorization`. **Body:** none. **Success:** 200. **Errors:** 404 `WALLET_NOT_FOUND`.

Returns only your balance. It may come from the cache. A transfer clears it for both users before responding.

```json
{"success":true,"data":{"amount":100000,"currency":"INR","formatted":"1000.00"}}
```

### POST /api/v1/transfers

**Token:** required. **Headers:** `Authorization`, `Idempotency-Key`. **Success:** 201.

**Errors:** 400 `VALIDATION_ERROR`, 400 `SAME_WALLET`, 404 `WALLET_NOT_FOUND`, 404 `RECEIVER_NOT_FOUND`, 422 `INSUFFICIENT_BALANCE`, 422 `IDEMPOTENCY_KEY_REUSED`.

Sends money to another user.

| Input | Rules |
| --- | --- |
| `Idempotency-Key` header | 1 to 255 visible ASCII characters without spaces, such as a new UUID |
| `receiver_email` | The email of another registered user |
| `amount` | A whole number of paise above zero |
| `currency` | `INR` |

The sender is always the owner of the token.

```sh
curl http://localhost:8080/api/v1/transfers \
  -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(uuidgen)" \
  -d '{"receiver_email":"ravi@example.com","amount":25050,"currency":"INR"}'
```

`201 Created`:

```json
{"success":true,"data":{"id":"20396ebd-6c49-4d71-a049-7fde0a9146ae","status":"completed","amount":{"amount":25050,"currency":"INR","formatted":"250.50"},"created_at":"2026-12-28T21:05:02.894577Z"}}
```

#### Retrying safely

Create one key per payment, and send the same key every time you retry it.

| Situation | Result |
| --- | --- |
| Same key, same request | The original response, plus the header `Idempotency-Replayed: true`. No money moves |
| Same key, different request | 422 `IDEMPOTENCY_KEY_REUSED` |
| The earlier attempt returned an error other than `TIMEOUT` or `INTERNAL_ERROR` | Nothing was saved, so the transfer is attempted again |
| Timeout, 5xx or lost connection | The outcome is unknown. Retry with the same key |

Keys belong to one user and are remembered for at least 24 hours.

## Error codes

| Status | Code | Meaning |
| --- | --- | --- |
| 400 | `INVALID_REQUEST` | The body is not valid JSON |
| 400 | `VALIDATION_ERROR` | A field or header is missing or not allowed; `message` says which |
| 400 | `SAME_WALLET` | You tried to pay yourself |
| 401 | `UNAUTHORIZED` | The token is missing or invalid |
| 401 | `TOKEN_EXPIRED` | Log in again |
| 401 | `INVALID_CREDENTIALS` | Wrong email or password |
| 404 | `NOT_FOUND` | No such URL |
| 404 | `WALLET_NOT_FOUND` | You have no INR wallet |
| 404 | `RECEIVER_NOT_FOUND` | Nobody has registered with that email |
| 405 | `METHOD_NOT_ALLOWED` | The URL exists, but not for this method |
| 409 | `EMAIL_TAKEN` | The email is already registered |
| 413 | `REQUEST_TOO_LARGE` | The body is over 1 MiB |
| 422 | `INSUFFICIENT_BALANCE` | You do not have enough money |
| 422 | `IDEMPOTENCY_KEY_REUSED` | The key was used for a different request |
| 500 | `INTERNAL_ERROR` | A fault on the server; the cause is only in its logs |
| 503 | `NOT_READY` | The database is unreachable (`/ready` only) |
| 503 | `TIMEOUT` | The request took too long; try again |
