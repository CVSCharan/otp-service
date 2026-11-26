# Delivery Adapters

The OTP service uses a **provider adapter pattern** — delivery channels (email, SMS) are implemented as pluggable interfaces. Swapping providers requires only a config change or a new adapter file, with zero changes to core logic.

---

## Interface Definition

All delivery adapters implement the following Go interface:

```go
// internal/providers/provider.go

type Message struct {
    To      string // E.164 phone or email address
    OTPCode string // The 6-digit OTP code (plaintext — only at this stage)
    Purpose string // "login", "signup", etc.
    AppName string // Human-readable app name for message template
}

type Provider interface {
    // ID returns the provider name used in logs and metrics.
    ID() string

    // Channel returns "sms" or "email".
    Channel() string

    // Send dispatches the OTP message. Returns provider's message ID on success.
    Send(ctx context.Context, msg Message) (providerMsgID string, err error)
}
```

---

## Available Adapters

### Email — Transactional HTTP APIs (Recommended) vs. SMTP

> **Why not EmailJS or Nodemailer?**
> - **EmailJS** is a client-side browser tool meant for contact forms — never use it for auth/OTPs.
> - **Nodemailer** is a Node.js library. Our service is in **Go**, which includes `knadh/otpgateway`'s built-in SMTP adapter (`providers/email/smtp`) **plus** HTTP API adapters over HTTPS (port 443).
> - **Why HTTP Email API > raw Gmail SMTP:** Cloud VPS providers often block outbound SMTP port 25/587, and Gmail caps at 500/day. HTTP APIs (Resend, ZeptoMail, AWS SES) work over HTTPS 443 and give high inbox placement.

| Email Provider | Free Tier | Paid Pricing | Best For |
|---|---|---|---|
| **Resend** | 3,000/mo free (100/day) | \$20/mo (50k) | Easiest setup, great for <3k OTPs/mo |
| **Zoho ZeptoMail** | 10,000 free test credits (6 mo) | \$2.50 per 10k emails (pay-as-you-go) | Best value in India, no monthly fee |
| **AWS SES** | Pay-as-you-go (62k/mo free if on EC2) | \$0.10 per 1k emails | Lowest cost at high scale |
| **SMTP** (`providers/email/smtp`) | Free (Zoho/Gmail) | \$0 | Local dev or custom Postfix |

### Email — SMTP (`providers/email/smtp`)

**Config keys:**

| Key | Required | Example |
|---|---|---|
| `SMTP_HOST` | ✅ | `smtp.gmail.com` |
| `SMTP_PORT` | ✅ | `587` |
| `SMTP_USER` | ✅ | `noreply@yourdomain.com` |
| `SMTP_PASS` | ✅ | `app_password_here` |
| `EMAIL_FROM` | ✅ | `"OTP Service" <noreply@yourdomain.com>` |
| `EMAIL_TEMPLATE` | ❌ | Path to custom HTML template |

**Supported SMTP providers (drop-in):**

| Provider | SMTP Host | Port | Notes |
|---|---|---|---|
| Gmail | `smtp.gmail.com` | 587 | Requires App Password (not account password) |
| Zoho Mail | `smtp.zoho.in` | 587 | Recommended for India |
| AWS SES | `email-smtp.<region>.amazonaws.com` | 587 | Needs SES identity verification |
| Postmark | `smtp.postmarkapp.com` | 587 | High deliverability |
| Your own Postfix | `localhost` | 25 | Full self-hosted |

**Email template** (HTML, Handlebars syntax):

```html
<!DOCTYPE html>
<html>
<body style="font-family:sans-serif; max-width:480px; margin:auto;">
  <h2>Your verification code</h2>
  <p>Use this code to {{purpose}} on <strong>{{appName}}</strong>:</p>
  <div style="font-size:36px; font-weight:bold; letter-spacing:8px; padding:20px; background:#f5f5f5; text-align:center;">
    {{otpCode}}
  </div>
  <p style="color:#888; font-size:12px;">
    This code expires in 5 minutes. Do not share it with anyone.
  </p>
</body>
</html>
```

---

### SMS — Fast2SMS (`providers/sms/fast2sms`)

**Best for:** India. Cheapest transactional SMS provider with DLT compliance.

**Config keys:**

| Key | Required | Example |
|---|---|---|
| `FAST2SMS_API_KEY` | ✅ | `your_api_key` |
| `FAST2SMS_SENDER_ID` | ❌ | `OTPSVC` (DLT-registered) |
| `FAST2SMS_ROUTE` | ❌ | `dlt` or `q` (quick) |

**DLT requirement:** As of 2021, TRAI mandates DLT registration for all transactional SMS in India. You need to register:
1. Your entity on the DLT portal (JioDLT / Vodafone / BSNL)
2. Your sender ID (e.g. `OTPSVC`)
3. Your message template (OTP template gets whitelisted with 30-min approval)

**API call:**

```
GET https://www.fast2sms.com/dev/bulkV2
  ?authorization=<API_KEY>
  &route=dlt
  &sender_id=OTPSVC
  &message=<DLT_TEMPLATE_ID>
  &variables_values=<OTP_CODE>
  &flash=0
  &numbers=<PHONE_WITHOUT_PLUS>
```

---

### SMS — MSG91 (`providers/sms/msg91`)

**Best for:** India, production-grade with higher reliability SLA.

**Config keys:**

| Key | Required | Example |
|---|---|---|
| `MSG91_AUTH_KEY` | ✅ | `your_auth_key` |
| `MSG91_TEMPLATE_ID` | ✅ | DLT-registered template ID |
| `MSG91_SENDER_ID` | ✅ | `OTPSVC` |

**API call (Send OTP):**

```
POST https://api.msg91.com/api/v5/otp
Content-Type: application/json
Authkey: <MSG91_AUTH_KEY>

{
  "template_id": "<TEMPLATE_ID>",
  "mobile": "91<PHONE_NUMBER>",
  "authkey": "<AUTH_KEY>",
  "otp": "<OTP_CODE>"
}
```

> MSG91 also offers a native OTP API (send + verify) — but we do NOT use their verify endpoint. OTP verification stays entirely within our service.

---

### SMS — Textlocal (`providers/sms/textlocal`)

**Best for:** India, alternative to Fast2SMS.

**Config keys:** `TEXTLOCAL_API_KEY`, `TEXTLOCAL_SENDER`, `TEXTLOCAL_TEMPLATE_ID`

---

### SMS — Custom HTTP (`providers/sms/http`)

A generic adapter for any SMS gateway that accepts HTTP POST requests. Useful for local GSM modems or custom gateways.

**Config keys:**

| Key | Required | Description |
|---|---|---|
| `SMS_HTTP_URL` | ✅ | Endpoint to POST to |
| `SMS_HTTP_METHOD` | ❌ | `POST` (default) or `GET` |
| `SMS_HTTP_BODY_TEMPLATE` | ✅ | JSON body template with `{{to}}` and `{{otp}}` placeholders |
| `SMS_HTTP_HEADERS` | ❌ | JSON object of extra headers |

**Example config:**
```toml
[sms.http]
url = "https://your-sms-gateway.com/send"
body_template = '{"to":"{{to}}","message":"Your OTP is {{otp}}. Valid for 5 minutes."}'
headers = '{"X-API-Key": "your-key"}'
```

---

### Primary + Fallback Failover (High Availability)

Because OTP is a login-critical layer, configuring a **fallback SMS provider** (`fallback_provider = "msg91"` when primary is `"fast2sms"`) prevents a single provider outage from locking users out:

```
Primary (Fast2SMS) → 5xx / timeout after 1 retry
        │
        ▼ (Circuit Breaker opens for 60s)
Fallback (MSG91)  → delivers OTP seamlessly
```

---

## Adding a New Provider

1. Create a new package under `internal/providers/sms/` or `internal/providers/email/`
2. Implement the `Provider` interface
3. Register the provider in `internal/providers/factory.go`:

```go
func New(cfg *config.Config) (Provider, error) {
    switch cfg.SMSProvider {
    case "fast2sms":
        return fast2sms.New(cfg), nil
    case "msg91":
        return msg91.New(cfg), nil
    case "textlocal":
        return textlocal.New(cfg), nil
    case "http":
        return httpProvider.New(cfg), nil
    default:
        return nil, fmt.Errorf("unknown SMS provider: %s", cfg.SMSProvider)
    }
}
```

4. Add the new provider's config keys to [`configuration.md`](./configuration.md)
5. Test with:

```go
func TestProvider_Send(t *testing.T) {
    // Always test against a sandbox/test number
    // Most Indian providers have test mode / sandbox credentials
}
```

---

## Delivery Failure Handling

OTP delivery is **time-sensitive** — if an SMS or email fails to send, the calling app must know immediately so it can show an error rather than leaving the user waiting for a code that never arrived.

```
Send attempt (synchronous with 5s timeout per attempt)
    │
    ├── Success → log providerMsgID, return 200 { otpId } to client
    │
    └── Failure (network timeout, 5xx from provider)
            │
            ├── Transient error? → Retry up to 2 times (500ms, 1s backoff)
            │                      within the same HTTP request (max ~8s total)
            │
            └── All attempts failed (or 4xx invalid number)
                    │
                    ├── Delete OTP from Redis (do not count against rate limit? optional)
                    ├── Log to audit as status = "failed"
                    └── Return 503 DELIVERY_FAILED to client
```

> **Why synchronous instead of a background queue (e.g. BullMQ/Asynq)?** Returning `200 OK` before delivery succeeds creates a "silent failure" UX bug where the app shows the OTP input screen even though the SMS gateway rejected the request. Synchronous delivery with a short Go `context.WithTimeout` (5s) + 1–2 fast retries gives immediate feedback. Audit logging, however, *is* asynchronous via a bounded Go channel so DB latency never slows down `/send`.

---

## Phased Channel Roadmap (Post-Release)

Because every channel implements the exact same `Provider` interface, adding new channels after Phase 1 requires **zero changes to `/send`, `/verify`, Redis, or client app integration** (apps just pass `"channel": "whatsapp"`):

| Phase | Channel | Provider / Mechanism | Cost (India) | Notes |
|---|---|---|---|---|
| **Phase 1** | **Email** | Resend / ZeptoMail / SMTP | ₹0 – ₹21/1k | Ready Day 1 (no DLT needed) |
| **Phase 1** | **SMS** | Fast2SMS (primary) + MSG91 (fallback) | ₹0.15–₹0.30/SMS | Requires TRAI DLT registration |
| **Phase 2** | **WhatsApp** | Meta WhatsApp Business API (Auth Template) | **₹0.115/msg** (+18% GST) | Cheaper than SMS; billed only on delivery |
| **Phase 2** | **Telegram** | Telegram Bot API | **₹0** | Instant, free for users who link bot |
| **Not Planned** | **iMessage** | — | — | No public Apple API; Mac-relay hacks break ToS |

---

## Provider Cost Comparison (India, Nov 2026)

| Provider | Cost/SMS | Min Recharge | DLT Support | API Quality |
|---|---|---|---|---|
| Fast2SMS | ₹0.15–0.25 | ₹100 | ✅ | Good |
| MSG91 | ₹0.18–0.30 | ₹500 | ✅ | Excellent |
| Textlocal | ₹0.18–0.28 | ₹200 | ✅ | Good |
| Vonage (global) | \$0.009–\$0.05 | \$10 | ❌ | Excellent |
