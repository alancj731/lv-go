# AI Outbound Calling Platform Architecture

## 1. Overview

The product has both an **Android application** and a **Next.js web frontend** that let users:

- Sign in.
- Create and configure reusable calling templates.
- Define reusable prompts, voices, and call behavior.
- Make calls immediately or schedule them for a future time.
- Review call status and results.
- View transcripts and summaries.
- Listen to call recordings.
- Receive notifications when calls finish.

The recommended architecture separates the **business backend** from the **realtime voice agent**:

- **Android / Kotlin** for the mobile app.
- **Next.js + TypeScript** for the web frontend.
- **Go** for the API, scheduling, business logic, reporting, billing, and call dispatch.
- **sqlc + pgx** for type-safe access to Supabase Postgres from Go, with SQL kept explicit and reviewable.
- **TypeScript + LiveKit Agents** for realtime voice conversations.
- **LiveKit Cloud** for realtime media, SIP, and managed agent hosting initially.
- **Twilio or Telnyx** as the PSTN/SIP carrier.
- **Supabase Auth + Postgres** for identity and the application source of truth.
- **AWS SQS** for durable background jobs.
- **EventBridge Scheduler** for future scheduled calls.
- **Supabase Storage** for call recordings.

---

## 2. High-Level Architecture

```text
Android App                         Next.js Web App
Kotlin / Jetpack Compose            TypeScript / React
        |                                  |
        +---------------+------------------+
                        | HTTPS + JWT
        v
+----------------------------+
|          Go API            |
|----------------------------|
| Authentication             |
| Users                      |
| Calling template config    |
| Prompts / immutable versions |
| Call creation              |
| Scheduling                 |
| Reports / Dashboard        |
| Recording authorization    |
| Billing                    |
+-------------+--------------+
              |
              v
            sqlc + pgx
              |
     +--------+-------------------+----------------+
     |                            |                |
     v                            v                v
Supabase Postgres       EventBridge Scheduler    Supabase Storage
                              |
                              v
                        SQS outbound-calls
                              |
                              v
                     Go Call Dispatcher
                              |
                              | LiveKit Server API
                              v
                       LiveKit Cloud
                  +-----------+-----------+
                  |                       |
                  v                       v
            Agent Dispatch            LiveKit SIP
                  |                       |
                  v                       v
       TypeScript LiveKit Agent      Twilio/Telnyx
                  |                       |
          STT -> LLM -> TTS               v
                  |                     PSTN
                  +--------- audio --------+
```

---

## 3. Frontend Applications

### Android stack

- Kotlin
- Jetpack Compose
- Retrofit/Ktor client for HTTP
- Supabase Auth
- Media3/ExoPlayer for recording playback
- Firebase Cloud Messaging for push notifications

### Next.js web stack

- Next.js
- TypeScript
- React
- Tailwind CSS or another component system
- Supabase Auth
- Native HTML5 audio for recording playback
- Server Components for mostly read-oriented pages where useful
- Client Components for interactive call creation, calling-template editing, and live status updates

Both frontends should use the same Go API and the same underlying user, calling-template, call, schedule, and billing data. Internally, calling templates retain the existing `agents` and `agent_versions` names for API and historical-call compatibility.

### Main screens

```text
Login / Registration

Dashboard
- Calls today
- Answer rate
- Successful calls
- Minutes
- Cost
- Upcoming calls

Calling Templates
- Prebuilt restaurant booking template
- Create custom template
- Reusable prompt
- Voice
- Language
- LLM
- STT
- TTS
- Behavior options

New Call
- Phone number
- Calling template
- Call-specific instructions
- Call now
- Schedule for later

Scheduled Calls

Call History

Call Detail
- Status
- Outcome
- Summary
- Transcript
- Recording
- Duration
- Hold time
- Cost

Settings / Billing
```

Neither the Android app nor the Next.js frontend should **run the phone call itself**. Once the user submits a request, the call runs completely in the cloud even if the mobile app or browser is closed.

---

## 4. Go Backend

Go owns the business/application layer.

### Responsibilities

- Authenticate API requests.
- Authorize access to user-owned records.
- Store calling-template configuration.
- Version reusable prompts, voices, and template settings.
- Create calls.
- Create scheduled calls.
- Send jobs to SQS.
- Create EventBridge schedules.
- Dispatch agents to LiveKit.
- Create SIP participants through LiveKit.
- Process LiveKit webhooks.
- Generate dashboard/report data.
- Generate temporary Supabase Storage recording URLs.
- Billing and usage tracking.

### Suggested Go services

```text
backend-go/

cmd/
├── api/
│   └── main.go
│
├── call-dispatcher/
│   └── main.go
│
└── analysis-worker/
    └── main.go

internal/
├── auth/
├── users/
├── agents/
├── calls/
├── schedules/
├── livekit/
├── queue/
├── storage/
├── reporting/
├── billing/
└── database/
    ├── db.go
    ├── queries/          # handwritten SQL used by sqlc
    └── generated/        # sqlc-generated Go code

db/
├── migrations/
└── queries/
    ├── users.sql
    ├── agents.sql
    ├── calls.sql
    ├── schedules.sql
    ├── billing.sql
    └── reporting.sql

sqlc.yaml
```

### API server

The API is a normal HTTP server.

Example endpoints:

```text
GET    /me

GET    /agents
POST   /agents
PUT    /agents/:id

POST   /calls
GET    /calls
GET    /calls/:id
GET    /calls/:id/recording

POST   /schedules
GET    /schedules
PUT    /schedules/:id
DELETE /schedules/:id

GET    /dashboard

POST   /webhooks/livekit
```

### Database access with sqlc

Use **sqlc** as the main data-access layer between Go and Supabase Postgres. The application team writes SQL directly, and sqlc generates type-safe Go methods and structs from those queries. Use **pgx** as the PostgreSQL driver/runtime.

```text
Go service / repository
        |
        v
   sqlc-generated Go
        |
        v
       pgx
        |
        v
Supabase Postgres
```

Keep SQL grouped by domain under `db/queries/`. Example:

```sql
-- name: GetCall :one
SELECT *
FROM calls
WHERE id = $1
  AND user_id = $2;

-- name: CreateCall :one
INSERT INTO calls (
    id, user_id, agent_version_id, phone_number, status
)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;
```

`go tool sqlc generate` produces Go code that can be called from repositories/services:

```go
call, err := queries.GetCall(ctx, db.GetCallParams{
    ID:     callID,
    UserID: userID,
})
```

Use sqlc for both CRUD and complex SQL. For dashboards and reporting, keep advanced PostgreSQL queries in `reporting.sql` rather than trying to express them through an ORM abstraction.

Recommended database tooling:

```text
Supabase Postgres
├── pgx              Go PostgreSQL driver/pool
├── sqlc             type-safe code generation from SQL
└── Supabase CLI     migrations, local reset, and deployment
```

The Go service layer should still enforce authorization and business rules. sqlc is a data-access mechanism, not the business layer.

---

## 5. Supabase Schema and Migrations

Use versioned SQL migrations under `supabase/migrations/`. The **Supabase CLI** owns the local reset and hosted deployment workflow, while **sqlc** generates type-safe Go code from the same migration history and handwritten queries.

Recommended flow:

```text
Versioned SQL migrations
        |
        v
Supabase Postgres
        ^
        |
sqlc + pgx
        ^
        |
Go Backend
```

Recommended database layout:

```text
supabase/
├── config.toml
└── migrations/
    └── 202608140001_initial.sql

backend-go/db/queries/
    ├── users.sql
    ├── agents.sql
    ├── calls.sql
    ├── billing.sql
    └── workers.sql
```

Typical development workflow:

```text
1. Create a migration with `supabase migration new <name>`.
2. Write and review the SQL migration.
3. Rebuild locally with `supabase db reset`.
4. Run `go tool sqlc generate` from `backend-go`.
5. Compile and test the Go backend.
6. Deploy with `supabase db push` after linking the intended project.
```

Keep responsibilities separate:

```text
Supabase CLI      -> migration creation, validation, and deployment
Supabase Auth     -> user identity and JWT issuance
Supabase Postgres -> application source of truth
sqlc              -> SQL query -> type-safe Go code generation
pgx               -> PostgreSQL runtime driver
```

Do not use sqlc as a migration system. It should consume the schema and queries, not own schema evolution.

---

## 5. Supabase Postgres

Supabase Postgres is the **source of truth**.

It should answer:

> What call was requested, what configuration was used, and what actually happened?

Suggested tables:

```text
users

agents
agent_versions

scheduled_calls
calls
call_analysis

recordings
usage
billing_events
```

### Important call fields

```text
calls

id
user_id
agent_version_id
scheduled_call_id

phone_number
status

livekit_room
sip_participant_id

dialed_at
answered_at
ended_at

duration_seconds
ring_seconds
conversation_seconds
hold_seconds
hold_count

result
summary
transcript

recording_key
cost
failure_reason

created_at
```

### Schema and query workflow

Use migrations as the authoritative database schema history. A typical development workflow is:

```text
1. Add or modify a migration
2. Apply migration locally
3. Add/update SQL in db/queries/*.sql
4. Run `go tool sqlc generate`
5. Compile/test Go code
6. Deploy migration before or with compatible application code
```

Do not manually edit sqlc-generated files. Review the handwritten SQL and migrations in pull requests.

---

## 6. Agent Versioning

Do not let a scheduled call automatically use a future modified prompt.

Use immutable agent versions:

```text
agents
   |
   +-- version 1
   +-- version 2
   +-- version 3
```

A call references an immutable agent version:

```text
agent_version_id
```

This preserves exactly:

- Prompt used.
- Voice used.
- Agent-authored behavior used.
- STT/TTS providers (models come from `platform_settings` at dispatch, like the Voice LLM).
- Business rules.

This is important for debugging and customer support.

---

## 7. Scheduling

Use **EventBridge Scheduler** for future execution.

Example:

```text
User schedules:
August 20, 2026
10:30 AM
America/Winnipeg

        |
        v
Go API
        |
        +-- insert scheduled_call
        |
        +-- create EventBridge schedule
                    |
                    | at scheduled time
                    v
                AWS SQS
```

Do not use SQS itself as a long-term scheduler.

---

## 8. AWS SQS

Use SQS for jobs that are ready to execute.

Recommended queues:

```text
outbound-calls
call-analysis
notifications
```

For the MVP, start with:

```text
outbound-calls
call-analysis
```

### SQS message

Keep messages small:

```json
{
  "call_id": "call_123"
}
```

Do not put large prompts or credentials into the queue.

The dispatcher loads authoritative data from PostgreSQL.

### Idempotency

SQS Standard may deliver messages more than once.

Before starting a call:

```text
SCHEDULED
    |
atomic update
    v
STARTING
```

If the worker sees:

```text
STARTING
ACTIVE
COMPLETED
```

it must not create another phone call.

Use a dead-letter queue after several failed attempts.

---

## 9. Go Call Dispatcher

The call dispatcher is a **daemon**, not an HTTP application.

```text
SQS
 |
 v
Go call-dispatcher
 |
 +-- load call from PostgreSQL
 +-- enforce CPS rate limit
 +-- dispatch LiveKit agent
 +-- update PostgreSQL
 |
 v
delete SQS message
```

The dispatcher stops at dispatch. The agent creates the SIP participant, through
`POST /internal/v1/calls/{id}/dial`, once it has joined the room:

```text
agent joins room -> POST /calls/:id/dial -> Go API -> create SIP participant
```

That ordering is deliberate. Dialing at dispatch time races the agent's startup,
and losing that race rings a real person into a room with no agent in it.

Example naming:

```text
api
call-dispatcher
analysis-worker
```

This avoids confusing the SQS worker with a LiveKit Agent worker.

---

## 10. Starting a LiveKit Call

The Go dispatcher uses the official LiveKit Go server SDK.

Typical sequence:

```text
1. Generate unique LiveKit room name.

2. CreateAgentDispatch
   - room
   - agent name
   - metadata

3. CreateSIPParticipant
   - SIP trunk
   - destination phone number
   - same room

4. LiveKit connects:
   AI agent <-> SIP participant
```

Dispatch metadata should be minimal:

```json
{
  "call_id": "call_123",
  "agent_version_id": "av_456"
}
```

Do not send API keys or the complete customer configuration through LiveKit metadata.

---

## 11. TypeScript LiveKit Agent Service

LiveKit Agents currently provides the realtime agent framework in TypeScript/Node.js and Python.

The TypeScript service handles the **actual realtime conversation**.

### Responsibilities

- Join the LiveKit room.
- Load call configuration.
- Build the agent.
- Configure STT.
- Configure LLM.
- Configure TTS.
- Maintain conversation state.
- Handle interruptions.
- Handle hold music / long waits.
- Execute tools.
- End the call appropriately.

Suggested structure:

```text
livekit-agent-ts/

src/
├── agent.ts
├── prompts/
│   ├── base.ts
│   └── build-prompt.ts
│
├── behavior/
│   ├── hold.ts
│   ├── voicemail.ts
│   ├── conversation.ts
│   └── termination.ts
│
├── tools/
│   ├── booking.ts
│   ├── transfer.ts
│   └── save-result.ts
│
└── providers/
    ├── llm/
    ├── stt/
    └── tts/
```

---

## 12. Where Agent Behavior Is Defined

Behavior is split between Go/PostgreSQL configuration and TypeScript realtime logic.

### Go / PostgreSQL

Stores customer-configurable agent behavior:

```text
system_prompt (optional reusable guidance; empty by default)
first_message
allow_voicemail
allow_transfer
allow_alternative_time

stt_provider
stt_model

tts_provider
tts_model
voice_id
```

Administrators configure separate Voice LLM and Analyze LLM OpenRouter models, the Deepgram STT
model, the ElevenLabs TTS model, maximum call time, and maximum hold time in `platform_settings`.
Call context reads the Voice LLM, STT model, and TTS model from that singleton, so changes also
apply to queued and scheduled calls; the STT and TTS providers still come from the agent version
because they are coupled to the selected voice. The database query contract exposes the Analyze
LLM independently for the post-call analyzer; that worker is not implemented yet. Before dialing,
the Go API reconciles the call's credit reservation with the current maximum call time.

### TypeScript

Implements realtime behavior:

```text
Agent instructions
AgentSession
tools
interruptions
turn handling
hold detection
voicemail handling
termination logic
```

The same generic TypeScript worker can therefore support many customers:

```text
Generic outbound agent
        |
        +-- Restaurant booking config
        +-- Doctor appointment config
        +-- Sales qualification config
        +-- Hotel reservation config
```

No new deployment is needed when a customer changes their prompt.

---

## 13. LiveKit Agent Lifecycle

The LiveKit agent service behaves like a daemon.

```text
Agent service starts
        |
        v
registers with LiveKit
        |
        v
waits for jobs
        |
        v
LiveKit dispatches job
        |
        v
agent job starts
        |
        v
AgentSession runs
        |
        v
call finishes
        |
        v
job ends
        |
        v
agent service remains available
```

When using LiveKit Cloud managed agent hosting, LiveKit runs this service for you.

When self-hosted, you run the same TypeScript service on AWS/ECS/EC2/Kubernetes.

---

## 14. Loading Agent Configuration

Recommended flow:

```text
Go dispatcher
     |
     | metadata: call_id
     v
LiveKit
     |
     v
TypeScript Agent
     |
     | GET /internal/calls/{call_id}/context
     v
Go API
     |
     v
Supabase Postgres
```

Example response:

```json
{
  "call_id": "call_123",

  "agent": {
    "prompt": "You are a restaurant booking assistant...",
    "language": "en",
    "max_hold_seconds": 600
  },

  "call": {
    "business_name": "Joey's",
    "phone": "+12045551234",
    "instruction": "Book a table for four around 7 PM"
  },

  "llm": {
    "provider": "gemini",
    "model": "gemini-flash"
  },

  "stt": {
    "provider": "deepgram"
  },

  "tts": {
    "provider": "elevenlabs",
    "voice_id": "voice_123"
  }
}
```

The TypeScript agent then builds `Agent` and `AgentSession`.

---

## 15. Provider Architecture

Keep vendor integrations behind provider abstractions.

### LLM

```text
LLMProvider
├── Gemini
├── OpenAI
├── DeepSeek
└── Anthropic
```

### STT

```text
STTProvider
├── Deepgram
├── AssemblyAI
└── others
```

### TTS

```text
TTSProvider
├── ElevenLabs
├── Cartesia
├── Deepgram
└── others
```

### Telephony

With the recommended LiveKit architecture:

```text
Backend
   |
   v
LiveKit SIP
   |
   +-- Twilio trunk
   +-- Telnyx trunk
```

Treat LiveKit as the call orchestration/channel layer and Twilio/Telnyx primarily as carriers unless you directly use their Voice APIs.

---

## 16. Hold / Queue Music

Long business queues should be handled inside the realtime TypeScript agent, not SQS.

State machine:

```text
DIALING
   |
RINGING
   |
CONNECTED
   |
CONVERSATION
   |
   +--> HOLD
          |
          +--> CONVERSATION
   |
COMPLETED
```

While `HOLD`:

- Keep the SIP call connected.
- Keep lightweight speech/hold monitoring active.
- Suppress normal LLM replies.
- Suppress TTS.
- Detect when a human returns.
- Track total hold time.
- Enforce a configurable maximum hold duration.

Store:

```text
hold_seconds
hold_count
```

so the dashboard can explain why a call lasted a long time.

---

## 17. Post-Call Analysis

When the call finishes:

```text
LiveKit webhook
       |
       v
Go API
       |
       v
SQS call-analysis
       |
       v
Analysis worker
       |
       v
LLM
       |
       v
Structured result
       |
       v
Supabase Postgres
```

Analyze:

- Transcript.
- Tool calls.
- Tool results.
- SIP/LiveKit metadata.

Do not trust the transcript alone for actions such as appointment creation.

Evidence priority:

```text
Tool/API success
      >
System/telephony events
      >
Explicit conversation evidence
      >
LLM inference
```

Example structured result:

```json
{
  "outcome": "appointment_booked",
  "goal_completed": true,
  "confidence": 0.96,
  "summary": "Appointment confirmed for Friday at 2 PM.",
  "callback_required": false,
  "do_not_call": false
}
```

---

## 18. Recordings

Do not store recordings on the application server.

Recommended:

```text
LiveKit Egress
      |
      v
Private Supabase Storage bucket (call-recordings)
```

Database stores only the object key:

```text
user_123/2026/08/call_123.ogg
```

Frontend playback flow:

```text
Android / Next.js
   |
   | GET /calls/call_123/recording
   v
Go API
   |
authorization check
   |
   v
Supabase Storage signed URL
   |
   v
Android Media3 player / browser audio player
```

Never expose permanent public recording URLs.

The bucket is private. Object keys start with the owner's user id, and a storage RLS
policy limits `authenticated` reads to that prefix. Uploads stay with the service role.
The Go API signs a 15-minute URL per playback request through the Supabase Storage
REST API (`POST /storage/v1/object/sign/<bucket>/<key>`), using `SUPABASE_SERVICE_ROLE_KEY`.

---

## 19. Authentication and User-Based Authorization

Recommended:

```text
Android / Next.js
   |
Supabase Auth
   |
JWT
   |
Go API
```

The Go API determines:

```text
JWT
 |
 v
user_id
 |
 v
authorized records
```

Derive `user_id` from the validated JWT. Do not trust a `user_id` submitted by either the Android client or the Next.js client for ownership or authorization decisions.

Each resource belongs directly to a user:

```text
user
├── agents
├── phone numbers
├── calls
├── schedules
├── recordings
├── usage
└── billing
```

---

## 20. Deployment

### MVP

```text
Frontend
-----------------------------
Next.js web app (Vercel or AWS)
Android app (Play Store)

AWS
-----------------------------
Go API
Go call-dispatcher
sqlc-generated data-access code + pgx
Supabase Postgres
Supabase CLI migrations
SQS
EventBridge

Supabase Storage
-----------------------------
Private call-recordings bucket

LiveKit Cloud
-----------------------------
LiveKit media
LiveKit SIP
TypeScript Agent deployment

Carrier
-----------------------------
Twilio or Telnyx
```

This keeps operations simple.

### Later

If agent-hosting cost becomes significant:

```text
Frontend
-----------------------------
Next.js web app (Vercel or AWS)
Android app (Play Store)

AWS
-----------------------------
Go API
Go dispatcher
TypeScript LiveKit Agent containers

        |
        v

LiveKit Cloud
-----------------------------
Media
Rooms
SIP
```

The TypeScript agent code can remain almost unchanged.

---

## 21. Recommended MVP Technology Stack

```text
Android
    Kotlin + Jetpack Compose

Web Frontend
    Next.js + TypeScript + React

Authentication
    Supabase Auth

Backend
    Go

Database Access
    sqlc + pgx

Database Migrations
    Supabase CLI

Database
    Supabase Postgres

Queue
    AWS SQS

Scheduling
    AWS EventBridge Scheduler

Recording Storage
    Supabase Storage

Realtime Agent
    TypeScript + LiveKit Agents

Realtime Media / SIP
    LiveKit Cloud

Carrier
    Twilio or Telnyx

STT
    Deepgram

LLM
    Gemini / OpenAI

TTS
    ElevenLabs

Post-call Analysis
    DeepSeek / OpenAI / Gemini
```

---

## 22. Final Responsibility Split

```text
Android / Next.js
=================
What does the user want?
Create and configure agents.
Create immediate and scheduled calls.
Show call status, results, transcripts, recordings, usage, and billing.


Go Backend
==========
Who is the user?
What are they allowed to do?
What configuration should be used?
When should the call run?
What happened?
How much did it cost?


Supabase Postgres + sqlc + pgx
==========
Execute explicit, type-safe PostgreSQL queries from Go.
Generate Go query methods and models from handwritten SQL.
Keep complex reporting SQL visible and reviewable.


AWS SQS / EventBridge
=====================
When is the job ready?
Which jobs still need processing?


LiveKit Cloud
=============
Realtime rooms
Media transport
SIP
Agent dispatch


TypeScript LiveKit Agent
========================
Actually conduct the conversation.
Listen.
Think.
Speak.
Call tools.
Handle interruptions.
Handle holds.


Twilio / Telnyx
===============
Phone number
SIP trunk
PSTN connectivity


Supabase Postgres
==========
Final application source of truth.


Supabase Storage
================
Recording storage (private `call-recordings` bucket).
```

---

## 23. Core Design Principles

1
2
2
3
4
5
6
7
8
9
10
11
