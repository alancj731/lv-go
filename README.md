# AI outbound calling platform

Monorepo scaffold derived from `ai_outbound_calling_architecture_with_nextjs_sqlc_atlas.md`.

## Projects

- `web-nextjs`: Next.js App Router frontend.
- `backend-go`: Go API and background workers, with Supabase Postgres and
  pgx/sqlc data access.
- `livekit-agent-ts`: LiveKit realtime voice agent.
- `mcp-server`: authenticated Streamable HTTP MCP server for AI clients.
- `android-app`: reserved Android application boundary.

## Development setup (Supabase Cloud)

1. Run `pnpm install` to install workspace dependencies and the pinned Supabase CLI.
2. Copy `.env.example` to `.env` and fill in provider credentials. Set
   `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` to a scoped dev IAM user's keys
   so local dev never needs an interactive AWS login; leave them blank to fall back
   to the SDK's default chain (`AWS_PROFILE` / SSO / instance role).
3. Link the hosted Supabase project with `pnpm supabase:link`.
4. Apply pending migrations to Supabase Cloud with `pnpm supabase:push`.
5. Generate Go database code with `pnpm db:generate`.
6. Set `CALL_RATE_CENTS_PER_MINUTE` and `INTERNAL_API_TOKEN`, then start the
   Go API with `pnpm dev:api`.
7. Start the LiveKit agent with `pnpm dev:agent` after configuring LiveKit.
8. In another terminal, start the onboarding/coupon and SQS publishing outbox worker with
   `pnpm dev:outbox`.
9. Start the call dispatcher with `pnpm dev:dispatcher` after the agent is available.
10. Start the web app with `pnpm dev:web`.
11. Start the authenticated MCP endpoint with `pnpm dev:mcp`.

To start the API, outbox worker, call dispatcher, LiveKit agent, web app, and MCP server
together, run `pnpm dev`. Its output is labelled by service; press `Ctrl+C` to
stop them all.

## MCP authentication

The MCP service is a stateless TypeScript Streamable HTTP server at
`MCP_PUBLIC_URL`. Supabase Auth is its OAuth 2.1 authorization server. The MCP
service verifies asymmetric Supabase JWTs against the project's JWKS and accepts
only OAuth access tokens containing a non-empty `client_id`; an ordinary web
session token is rejected. It forwards that verified user token to the Go API,
so every contact, call, profile, template, schedule, and credit query retains the
same ownership checks as the web application.

Set the local service address in `.env`:

```dotenv
MCP_HOST=127.0.0.1
MCP_PORT=3001
MCP_PUBLIC_URL=http://127.0.0.1:3001/mcp
BACKEND_API_URL=http://127.0.0.1:8080
MCP_REQUEST_STATE_SECRET=replace-with-at-least-32-random-bytes
```

`SUPABASE_URL` must also be set. `MCP_PUBLIC_URL` is the canonical resource URL
published to clients and must be the externally reachable `/mcp` URL. Production
URLs must use HTTPS; loopback HTTP is allowed for local development.
`BACKEND_API_URL` is the Go API address as seen by the MCP container or process.
Every MCP replica must share the same `MCP_REQUEST_STATE_SECRET`; generate one
for production with `openssl rand -base64 48` and store it as a Dokploy secret.

The server exposes `whoami` plus these API tools:

- `list_contacts` and `get_contact`
- `list_calls` and `get_call`
- `get_credit_balance`
- `list_caller_profiles` and `list_calling_templates`
- `place_call`, `schedule_call`, and `cancel_scheduled_call`

Placing or scheduling a call requires an MCP confirmation round trip. The
confirmation is signed, expires after ten minutes, is bound to the authenticated
user and OAuth client, and carries a stable idempotency key. MCP clients cannot
override a contact's do-not-call status. Newer MCP clients receive an interactive
confirmation request; 2025-era clients receive a signed confirmation token and
repeat the unchanged tool call with that token after the user approves.

### Configure Supabase OAuth

The checked-in `supabase/config.toml` enables OAuth, dynamic client registration,
and the `/oauth/consent` authorization path for a local Supabase stack. This
repository normally uses Supabase Cloud, where the equivalent settings must be
enabled in the dashboard:

1. Under **Authentication → JWT Signing Keys**, use an asymmetric ES256 or RS256
   signing key. The MCP server intentionally rejects legacy HS256 tokens.
2. Under **Authentication → URL Configuration**, set the Site URL to the origin
   serving `web-nextjs`, such as `http://127.0.0.1:3000` locally.
3. Under **Authentication → OAuth Server**, enable the OAuth server, set the
   authorization path to `/oauth/consent`, and enable dynamic client registration.

The Next.js route loads the pending authorization request, preserves it through
sign-in, and lets the user approve or deny the requesting client. OAuth metadata
and `GET /healthz` are deliberately public so clients can discover and monitor
the server; every method on `/mcp` requires a valid bearer token.

Start both user-facing parts locally:

```sh
pnpm dev:web
pnpm dev:mcp
```

Connect Codex using its OAuth-capable HTTP transport:

```sh
codex mcp add callperator --url http://127.0.0.1:3001/mcp
codex mcp login callperator --oauth-client-registration dcr
```

Connect Claude Code, then select the server from `/mcp` to authenticate in the
browser:

```sh
claude mcp add --transport http callperator http://127.0.0.1:3001/mcp
```

If startup reports an OAuth discovery error, verify that the Supabase OAuth
server and dynamic registration are enabled and that `SUPABASE_URL` names the
same project that serves the consent flow. Run the focused checks with:

```sh
pnpm --filter callperator-mcp-server test
pnpm --filter callperator-mcp-server typecheck
pnpm --filter callperator-mcp-server lint
```

## Go backend

The Core API is served under `/v1`; `/healthz` and `/readyz` are unversioned.
Public endpoints require a Supabase access token in `Authorization: Bearer`.
Catalog administration and the LiveKit agent context/lifecycle endpoints use
the separate `INTERNAL_API_TOKEN` and `/internal/v1` prefix. LiveKit webhook
requests are verified with the project's API key and secret.

The web workspace uses Supabase `app_metadata.role` for administrator access.
Administrators can choose separate Voice and Analyze OpenRouter models and platform-wide call limits
through the protected `/v1/admin/settings` route. Promote an existing Supabase user
with the server-side secret from the ignored `.env` file:

Voice LLM and Analyze LLM search OpenRouter's live model catalog while the administrator types.
Choosing `gpt-4.1-mini`, for example, stores the canonical `openai/gpt-4.1-mini` ID.

```sh
pnpm admin:set -- user@example.com
```

The user must sign out and back in after promotion so Supabase issues a JWT with
the updated claim. The Supabase secret key is never sent to the browser.

An administrator can also change an existing user's password by email. The
script prompts for the new password twice without echoing it or putting it in
the shell history:

```sh
pnpm admin:password -- user@example.com
```

Populate or refresh the voice catalog from the configured ElevenLabs account
while the Go API is running:

```sh
pnpm voices:sync
```

To let the admin workspace discover and register the first voice-capable Twilio
line automatically, set `TWILIO_ACCOUNT_SID` and `TWILIO_AUTH_TOKEN` in `.env`.
The credentials need permission to list Incoming Phone Numbers.

Immediate and scheduled call requests require an `Idempotency-Key` header.
Creating a call validates ownership and do-not-call state, captures immutable
caller/contact/voice snapshots, reserves the configured maximum call cost, and
writes an outbox event in the same PostgreSQL transaction. The outbox worker
processes automatic onboarding coupons, publishes immediate-call jobs to SQS, and
creates one-time EventBridge schedules for future calls. Set
`OUTBOUND_CALLS_QUEUE_ARN` and `EVENTBRIDGE_SCHEDULER_ROLE_ARN` for the outbox
worker. The Scheduler role must trust `scheduler.amazonaws.com` and allow
`sqs:SendMessage` to that queue; the outbox worker's AWS identity needs
`scheduler:CreateSchedule`, `scheduler:GetSchedule`, and `iam:PassRole`. That
identity is the dev IAM user from `.env` locally and the task or instance role in a
deployment; the same permissions apply either way, and the dev user should point at
a dev queue and schedule group so a local run cannot place production calls.
Completed one-time schedules delete themselves from EventBridge. A custom
`EVENTBRIDGE_SCHEDULE_GROUP` must already exist; otherwise leave it as `default`.
If the worker is briefly unavailable, scheduled calls that are no more than 15
minutes late are sent immediately when it recovers. Older pending schedules are
marked failed instead of unexpectedly calling recipients, and their reserved
credits are released.
The call dispatcher consumes those jobs idempotently and dispatches the LiveKit
agent; the agent itself then asks the API to place the outbound leg. Post-call
analysis remains a future adapter.

### Stripe credit purchases

Every newly registered account receives $5 USD of trial call credit atomically
with its credit account and ledger entry. The Billing & Credit screen offers
$10, $25, $50, and $100 packages through Stripe-hosted Checkout. Callperator
never receives card numbers; after a successful payment, Stripe associates the
card with the user's Stripe Customer so a later checkout can reuse it.

Set `STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET`, and the browser-visible base
URL in `WEB_APP_URL`. In Stripe, create a webhook endpoint at
`<BACKEND_API_URL>/webhooks/stripe` for these events:

- `checkout.session.completed`
- `checkout.session.async_payment_succeeded`

The signed webhook is the only path that adds purchased credit. It verifies the
paid amount, currency, user, purchase, Checkout Session, and PaymentIntent, then
updates the purchase, balance, append-only ledger, and provider-event record in
one PostgreSQL transaction. Stripe retries and distinct duplicate events cannot
credit the same purchase twice.

Call recordings live in the private `call-recordings` Supabase Storage bucket.
Object keys are `<user_id>/<yyyy>/<mm>/<call_id>.ogg`, storage RLS limits reads
to the owning user, and `GET /v1/calls/{id}/recording` returns a 15-minute signed
URL. Set `SUPABASE_SERVICE_ROLE_KEY` (and optionally `RECORDINGS_BUCKET`) for the
API to sign those links.

Recording itself starts when the voice agent reports that the call was answered,
so unanswered calls cost no egress minutes. LiveKit egress writes the audio-only
OGG file straight into the bucket over Supabase Storage's S3-compatible endpoint —
nothing is stored on AWS — and the `egress_ended` webhook marks the recording
ready. Two prerequisites, or calls simply are not recorded:

- Apply `supabase/migrations/202608160003_call_recordings_bucket.sql`, which
  creates the private bucket and its read policy.
- Set `RECORDINGS_S3_ENDPOINT`, `RECORDINGS_S3_REGION`,
  `RECORDINGS_S3_ACCESS_KEY_ID`, and `RECORDINGS_S3_SECRET_ACCESS_KEY` from the
  Supabase dashboard under Storage → S3 Access Keys. These keys bypass storage
  RLS, so keep them server-side. The API logs `call recording disabled` at
  startup when they are incomplete.

## LiveKit voice agent

`livekit-agent-ts` is the generic outbound voice worker. It loads each call's
frozen configuration from the Go API, waits for the deterministic SIP
participant to reach `sip.callStatus=active`, then runs OpenAI, Deepgram, and
ElevenLabs directly. It reports answer/final lifecycle events and the user and
assistant transcript back to Go. The Go API and LiveKit webhook handler settle
the call idempotently, including releasing credit for unanswered calls.

Before greeting, the worker uses LiveKit's answering-machine detection (AMD)
with the configured OpenRouter LLM and Deepgram STT. Detection starts before
dialing and listens to the call's SIP participant. The worker keeps outbound
audio muted until the greeting has been classified and the answer event has
been persisted. Voicemail and full/unconfigured mailboxes end silently, with
`voicemail_detected` or `voicemail_unavailable` as the reported failure code.
No message or goodbye is played. Human, IVR, and uncertain results proceed to
the configured greeting; a silent answer normally takes about 10 seconds to
resolve as uncertain. Detection is probabilistic and adds greeting latency.

The `voicemail_detected` LLM tool also provides a silent hangup path when the
agent recognizes voicemail later, such as after a transfer. Classifier errors
end silently with `voicemail_detection_failed`; reaching the call limit during
classification ends silently with `voicemail_detection_timeout`. The current
policy always hangs up on detected voicemail, regardless of the legacy
`allow_voicemail` database field. Voicemail still counts as answered for billing:
the existing started-minute charge and reservation settlement apply.

For local development, set `BACKEND_API_URL=http://localhost:8080` and run:

```sh
pnpm dev:api
pnpm dev:agent
```

For LiveKit Cloud, `BACKEND_API_URL` must be an HTTPS URL reachable from the
managed worker. Deploy from the service directory so its standalone lockfile
and Dockerfile are the build context:

```sh
cd livekit-agent-ts
lk agent create
lk agent status
```

Configure the LiveKit project webhook destination as
`<BACKEND_API_URL>/webhooks/livekit`. The deployment needs the existing LiveKit
credentials, `INTERNAL_API_TOKEN`, `OPENROUTER_API_KEY`, `DEEPGRAM_API_KEY`, and
`ELEVEN_API_KEY` as secrets. Do not upload `.env`. `LIVEKIT_AGENT_NAME` must match
the dispatcher's, and the LiveKit credentials must name the same project — a
mismatch, a missing secret, or a `BACKEND_API_URL` the worker cannot reach all
end the same way: the worker never registers or aborts on startup, no agent joins
the room, and the callee hears silence.

The Go API also needs `OPENROUTER_API_KEY` so the administrator's Global Settings
page can verify a model ID without exposing that credential to the browser.

Because that failure is invisible from the phone's side, **the agent places the
outbound leg, not the dispatcher**. The dispatcher only creates the room and the
agent dispatch and leaves the call in `starting`. Once the agent has loaded the
call and joined the room, it calls `POST /internal/v1/calls/{id}/dial` and the API
creates the SIP participant. The phone therefore rings only when an agent is
provably in the room, and a slow cold start delays a call instead of ringing
someone into silence. If the agent never arrives, the room's empty timeout ends it
and the LiveKit webhook fails the call and releases the credit reservation.

The API needs `LIVEKIT_URL` and `LIVEKIT_SIP_OUTBOUND_TRUNK_ID` for this and
refuses to start without them. Check a stuck call with `lk agent status` and
`lk dispatch list --room call-<call_id>`.

Run local development with `DEV_SKIP=agent` while a Cloud agent is deployed.
Otherwise two workers register under the same `LIVEKIT_AGENT_NAME` and a dispatch
lands on whichever claims it first.

The API contract is documented in `backend-go/openapi.yaml`. Run the backend
checks with:

```sh
cd backend-go
go test ./...
go test -race ./...
go vet ./...
```

## Hosted Supabase

### Create a CLI access token

1. Sign in to the [Supabase dashboard](https://supabase.com/dashboard).
2. Open [Account Settings → Access Tokens](https://supabase.com/dashboard/account/tokens).
3. Select **Generate new token** and give it a recognizable name, such as
   `lv-go-local`.
4. Copy the generated token. It begins with `sbp_` and should be treated as a
   secret.

### Configure and link the project

Copy the project reference from the project dashboard URL
(`https://supabase.com/dashboard/project/<project-ref>`) and add it with the
access token to the ignored `.env` file:

```dotenv
SUPABASE_PROJECT_REF=yourprojectref
SUPABASE_ACCESS_TOKEN=sbp_your_personal_access_token
# Optional; omit this to enter the database password interactively.
SUPABASE_DB_PASSWORD=your_database_password
```

Set `DATABASE_URL` to the hosted Postgres connection string used by the Go API.
The backend uses `SUPABASE_URL` when provided, or derives the standard project
URL from `SUPABASE_PROJECT_REF`.
Do not add real credentials to `.env.example` or commit the `.env` file. Then
link the repository and preview and deploy pending cloud migrations:

```sh
pnpm supabase:link
pnpm supabase:push --dry-run
pnpm supabase:push
```

Both scripts load `.env` and invoke the workspace-pinned Supabase CLI without
printing credentials. The link script validates `SUPABASE_PROJECT_REF`; both
commands require `SUPABASE_ACCESS_TOKEN`. Keep the personal access token,
database password, and connection string only in the ignored `.env` file; do
not commit them. This repository uses Supabase Cloud and does not require a
local Supabase stack.

Alternatively, omit `SUPABASE_ACCESS_TOKEN` from `.env` and authenticate in the
CLI credential store with `pnpm exec supabase login`. In that case, run the CLI
link command directly because `pnpm supabase:link` intentionally requires the
environment token for reproducible setup.

## Generate database code with sqlc

sqlc reads the Supabase migration and the handwritten SQL in
`backend-go/db/queries/`, then generates type-safe Go models and query methods in
`backend-go/internal/database/generated/`.

Go 1.26 or newer is required. Confirm Go is available:

```sh
go version
```

On macOS, install it with Homebrew if necessary:

```sh
brew install go
```

From the repository root, generate the database package with:

```sh
pnpm db:generate
```

The equivalent command from `backend-go` is:

```sh
go tool sqlc generate
```

sqlc 1.31.1 is pinned in `backend-go/go.mod` as a Go tool dependency, so do not
run `sqlc generate` directly and do not install a separate global sqlc binary.
Regenerate after changing a migration or any file under `backend-go/db/queries/`.

Code generation does not create or update database tables. Apply database
migrations separately with `pnpm supabase:push`.

Use `pnpm build` for both TypeScript projects and `cd backend-go && go test ./...` for Go.
