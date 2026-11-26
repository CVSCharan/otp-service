# API Reference

## Base URL

```
https://otp.yourdomain.com/api/v1
```

---

## Authentication

All endpoints (except `/health` and `/metrics`) require HTTP Basic Authentication using the app's **namespace** as the username and its **secret** as the password.

```
Authorization: Basic base64(namespace:secret)
```

**Example:**
```
Authorization: Basic YXBwLWE6bXlzZWNyZXQxMjM=
```

Namespaces and secrets are provisioned by the service administrator. See [`configuration.md`](./configuration.md).

---

## Endpoints

### `POST /api/v1/otp/send`

Generate and send an OTP to the given identifier.

#### Request

```http
POST /api/v1/otp/send
Authorization: Basic <credentials>
Content-Type: application/json
```

```json
{
  "identifier": "+919876543210",
  "channel": "sms",
  "purpose": "login",
  "metadata": {
    "userId": "usr_abc123"
  }
}
```

| Field | Type | Required | Description |
|---|---|---|---|
| `identifier` | string | ✅ | Phone number (E.164, e.g. `+919876543210`) or email address |
| `channel` | string | ✅ | `"sms"` or `"email"` |
| `purpose` | string | ✅ | `"login"`, `"signup"`, `"reset"`, or any custom string |
| `metadata` | object | ❌ | Arbitrary key-value pairs stored in audit log (max 2 KB, **no PII**) |

> **Request Limits & Headers:**
> - Max request body size: **16 KB** (`413 Payload Too Large` if exceeded)
> - Optional `X-Request-ID` header is echoed back and logged for tracing
> - Optional `Idempotency-Key` header (UUID, 60s TTL) prevents duplicate SMS sends on network retries

#### Response `200 OK`

```json
{
  "success": true,
  "otpId": "otp_8f3k2m9xABC",
  "expiresIn": 300,
  "retryAfter": 60
}
```

| Field | Type | Description |
|---|---|---|
| `otpId` | string | Opaque ID used for subsequent verify/resend calls |
| `expiresIn` | integer | Seconds until this OTP expires |
| `retryAfter` | integer | Minimum seconds before resend is allowed |

#### Response `400 Bad Request`

```json
{
  "success": false,
  "error": "VALIDATION_ERROR",
  "message": "identifier is required"
}
```

#### Response `401 Unauthorized`

```json
{
  "success": false,
  "error": "UNAUTHORIZED",
  "message": "Invalid namespace or secret"
}
```

#### Response `429 Too Many Requests`

```json
{
  "success": false,
  "error": "RATE_LIMITED",
  "message": "Too many OTP requests for this identifier",
  "retryAfter": 1847
}
```

#### Response `503 Service Unavailable`

```json
{
  "success": false,
  "error": "DELIVERY_FAILED",
  "message": "Failed to send OTP via SMS provider"
}
```

---

### `POST /api/v1/otp/verify`

Verify the OTP code entered by the user.

#### Request

```http
POST /api/v1/otp/verify
Authorization: Basic <credentials>
Content-Type: application/json
```

```json
{
  "otpId": "otp_8f3k2m9xABC",
  "otp": "482917"
}
```

| Field | Type | Required | Description |
|---|---|---|---|
| `otpId` | string | ✅ | The `otpId` returned from `/send` |
| `otp` | string | ✅ | The 6-digit code entered by the user |

#### Response `200 OK` — Valid OTP

```json
{
  "success": true,
  "valid": true,
  "identifier": "+919876543210",
  "purpose": "login"
}
```

#### Response `200 OK` — Invalid / Expired / Max Attempts

```json
{
  "success": true,
  "valid": false,
  "error": "INVALID"
}
```

Possible `error` values when `valid` is `false`:

| Error | Meaning |
|---|---|
| `INVALID` | Wrong OTP code (attempts incremented) |
| `EXPIRED` | OTP TTL has elapsed or already verified |
| `MAX_ATTEMPTS_REACHED` | 5 wrong attempts; OTP is now void |
| `NOT_FOUND` | `otpId` does not exist in store |

#### Response `401 Unauthorized`

Same as `/send`.

#### Response `400 Bad Request`

```json
{
  "success": false,
  "error": "VALIDATION_ERROR",
  "message": "otp must be a 6-digit string"
}
```

---

### `POST /api/v1/otp/resend`

Resend the OTP for an existing `otpId`. Subject to resend cooldown.

#### Request

```http
POST /api/v1/otp/resend
Authorization: Basic <credentials>
Content-Type: application/json
```

```json
{
  "otpId": "otp_8f3k2m9xABC"
}
```

#### Response `200 OK`

```json
{
  "success": true,
  "otpId": "otp_8f3k2m9xABC",
  "expiresIn": 300,
  "retryAfter": 60
}
```

> A resend **resets the TTL** and **generates a new OTP code**, replacing the previous one in Redis. It **preserves** the existing failed-attempt counter (so attackers cannot reset their 5-guess budget) and is capped at **2 resends** per `otpId`.

#### Response `429 Too Many Requests` — Cooldown Active

```json
{
  "success": false,
  "error": "RESEND_COOLDOWN",
  "message": "Please wait before requesting another OTP",
  "retryAfter": 42
}
```

#### Response `404 Not Found`

```json
{
  "success": false,
  "error": "NOT_FOUND",
  "message": "OTP session not found or already expired"
}
```

---

### `GET /health`

Health check endpoint. No authentication required.

#### Response `200 OK`

```json
{
  "status": "ok",
  "redis": "connected",
  "db": "connected",
  "uptime": 86423
}
```

#### Response `503 Service Unavailable`

```json
{
  "status": "degraded",
  "redis": "disconnected",
  "db": "connected",
  "uptime": 86423
}
```

---

### `GET /metrics`

Prometheus metrics endpoint. Should be restricted to internal networks only (not exposed publicly via Nginx).

Returns Prometheus text format exposition data.

---

## Error Code Reference

| Code | HTTP Status | Meaning |
|---|---|---|
| `VALIDATION_ERROR` | 400 | Missing or invalid request fields |
| `UNAUTHORIZED` | 401 | Invalid namespace/secret |
| `NOT_FOUND` | 404 | OTP session not found |
| `RATE_LIMITED` | 429 | Too many send attempts for identifier |
| `RESEND_COOLDOWN` | 429 | Resend requested too soon |
| `DELIVERY_FAILED` | 503 | SMS or email provider returned an error |
| `INTERNAL_ERROR` | 500 | Unexpected server error |

---

## Rate Limits Summary

| Limit | Value | Scope |
|---|---|---|
| Max OTP sends | 3 per hour | Per `namespace` + `identifier` |
| Max verify attempts | 5 per OTP | Per `otpId` |
| Resend cooldown | 60 seconds | Per `otpId` |
| OTP expiry | 300 seconds | Per `otpId` |

All limits are configurable. See [`configuration.md`](./configuration.md).

---

## SDK / Integration Example

### cURL

```bash
# Send OTP
curl -X POST https://otp.yourdomain.com/api/v1/otp/send \
  -H "Authorization: Basic $(echo -n 'app-a:mysecret123' | base64)" \
  -H "Content-Type: application/json" \
  -d '{"identifier":"+919876543210","channel":"sms","purpose":"login"}'

# Verify OTP
curl -X POST https://otp.yourdomain.com/api/v1/otp/verify \
  -H "Authorization: Basic $(echo -n 'app-a:mysecret123' | base64)" \
  -H "Content-Type: application/json" \
  -d '{"otpId":"otp_8f3k2m9xABC","otp":"482917"}'
```

### JavaScript (fetch)

```js
const BASE = 'https://otp.yourdomain.com/api/v1';
const AUTH = btoa('app-a:mysecret123');
const headers = {
  'Authorization': `Basic ${AUTH}`,
  'Content-Type': 'application/json',
};

// Send
const { otpId } = await fetch(`${BASE}/otp/send`, {
  method: 'POST',
  headers,
  body: JSON.stringify({ identifier: '+919876543210', channel: 'sms', purpose: 'login' }),
}).then(r => r.json());

// Verify
const result = await fetch(`${BASE}/otp/verify`, {
  method: 'POST',
  headers,
  body: JSON.stringify({ otpId, otp: userInput }),
}).then(r => r.json());

if (result.valid) {
  // proceed with login
}
```

### Python (requests)

```python
import requests, base64

BASE = "https://otp.yourdomain.com/api/v1"
creds = base64.b64encode(b"app-a:mysecret123").decode()
headers = {"Authorization": f"Basic {creds}", "Content-Type": "application/json"}

# Send
res = requests.post(f"{BASE}/otp/send", json={
    "identifier": "+919876543210",
    "channel": "sms",
    "purpose": "login"
}, headers=headers)
otp_id = res.json()["otpId"]

# Verify
res = requests.post(f"{BASE}/otp/verify", json={
    "otpId": otp_id,
    "otp": user_input
}, headers=headers)
print(res.json())  # { "valid": True, "identifier": "...", "purpose": "login" }
```
