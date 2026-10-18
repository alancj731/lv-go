import { createHash, randomUUID } from "node:crypto";
import {
  acceptedContent,
  createRequestStateCodec,
  inputRequired,
  McpServer,
  type AuthInfo,
  type CallToolResult,
  type InputRequiredResult,
  type ServerContext,
} from "@modelcontextprotocol/server";
import * as z from "zod/v4";
import { BackendApiError, CallperatorBackendClient } from "./backend-client.ts";
import {
  CallDetailSchema,
  CallListSchema,
  CallSchema,
  CallerProfileListSchema,
  CallingTemplateListSchema,
  ConfirmationSchema,
  ContactListSchema,
  ContactSchema,
  CreditBalanceSchema,
  PaginationInputSchema,
  PlaceCallInputSchema,
  PlaceCallToolResultSchema,
  ScheduleCallInputSchema,
  ScheduleCallResultSchema,
  ScheduleCallToolResultSchema,
  UuidSchema,
  type CallInput,
  type ScheduleCallInput,
} from "./mcp-schemas.ts";

const IdentitySchema = z.object({
  user_id: z.string().min(1),
  client_id: z.string().min(1),
});

const BackendCreditSchema = CreditBalanceSchema.omit({ available_cents: true });

type ConfirmationAction = "place_call" | "schedule_call";
type ConfirmationState = {
  action: ConfirmationAction;
  arguments_hash: string;
  idempotency_key: string;
};

type McpServerDependencies = {
  backendApiUrl: URL;
  requestStateSecret: string;
  protocolEra: "legacy" | "modern";
  fetch?: typeof fetch;
};

type PreparedCall = {
  body: {
    agent_id: string;
    caller_profile_id: string;
    voice_id?: string;
    contact_id?: string;
    to_phone_e164?: string;
    instructions?: string;
    caller_context_fields: string[];
  };
  confirmation: {
    destination: string;
    callingTemplate: string;
    callerProfile: string;
    voice: string;
    balance: z.infer<typeof CreditBalanceSchema>;
  };
};

class McpToolError extends Error {
  readonly code: string;
  readonly fields: Record<string, string> | undefined;

  constructor(code: string, message: string, fields?: Record<string, string>) {
    super(message);
    this.name = "McpToolError";
    this.code = code;
    this.fields = fields;
  }
}

function result<T extends Record<string, unknown>>(value: T): CallToolResult {
  return {
    content: [{ type: "text", text: JSON.stringify(value) }],
    structuredContent: value,
  };
}

function errorResult(error: unknown): CallToolResult {
  let code = "internal_error";
  let message = "The MCP tool could not complete the request";
  let fields: Record<string, string> | undefined;

  if (error instanceof BackendApiError || error instanceof McpToolError) {
    code = error.code;
    message = error.message;
    fields = error.fields;
  } else if (error instanceof Error && error.name === "AbortError") {
    code = "request_cancelled";
    message = "The request was cancelled";
  } else if (error instanceof z.ZodError) {
    code = "invalid_backend_response";
    message = "The Callperator API returned an invalid response";
  }

  const body = { error: { code, message, ...(fields ? { fields } : {}) } };
  return {
    content: [{ type: "text", text: JSON.stringify(body) }],
    isError: true,
  };
}

async function runTool(
  callback: () => Promise<CallToolResult | InputRequiredResult>,
): Promise<CallToolResult | InputRequiredResult> {
  try {
    return await callback();
  } catch (error) {
    return errorResult(error);
  }
}

function argumentsHash(value: unknown): string {
  return createHash("sha256").update(JSON.stringify(value)).digest("hex");
}

function ensureScheduleIsValid(input: ScheduleCallInput): void {
  if (new Date(input.scheduled_for).getTime() < Date.now() + 60_000) {
    throw new McpToolError(
      "validation_error",
      "scheduled_for must be at least one minute in the future",
      { scheduled_for: "must be at least one minute in the future" },
    );
  }
  try {
    new Intl.DateTimeFormat("en", { timeZone: input.timezone }).format();
  } catch {
    throw new McpToolError(
      "validation_error",
      "timezone must be a valid IANA timezone",
      { timezone: "must be a valid IANA timezone" },
    );
  }
}

async function prepareCall(
  client: CallperatorBackendClient,
  input: CallInput,
  signal: AbortSignal,
): Promise<PreparedCall> {
  const [templatesValue, profilesValue, creditsValue, contactValue] =
    await Promise.all([
      client.request("/v1/agents", { signal }),
      client.request("/v1/caller-profiles", { signal }),
      client.request("/v1/billing/credits", { signal }),
      input.contact_id
        ? client.request(`/v1/contacts/${input.contact_id}`, { signal })
        : Promise.resolve(undefined),
    ]);

  const templates = CallingTemplateListSchema.parse(templatesValue);
  const profiles = CallerProfileListSchema.parse(profilesValue);
  const credits = BackendCreditSchema.parse(creditsValue);
  const contact = contactValue ? ContactSchema.parse(contactValue) : undefined;
  const callingTemplate = templates.items.find(
    (item) => item.id === input.calling_template_id,
  );
  if (!callingTemplate) {
    throw new McpToolError("not_found", "The calling template was not found", {
      calling_template_id: "not found",
    });
  }
  const callerProfile = profiles.items.find(
    (item) => item.id === input.caller_profile_id,
  );
  if (!callerProfile) {
    throw new McpToolError("not_found", "The caller profile was not found", {
      caller_profile_id: "not found",
    });
  }
  if (contact?.do_not_call_at) {
    throw new McpToolError(
      "do_not_call",
      "The selected contact is marked do-not-call",
      { contact_id: "contact is marked do-not-call" },
    );
  }

  const callerContextFields = input.caller_context_fields ?? [
    "preferred_name",
    "business_name",
    ...(callerProfile.callback_phone_e164 ? ["callback_phone"] : []),
  ];
  const balance = {
    ...credits,
    available_cents: credits.balance_cents - credits.reserved_cents,
  };

  return {
    body: {
      agent_id: input.calling_template_id,
      caller_profile_id: input.caller_profile_id,
      ...(input.voice_id ? { voice_id: input.voice_id } : {}),
      ...(input.contact_id ? { contact_id: input.contact_id } : {}),
      ...(input.to_phone_e164 ? { to_phone_e164: input.to_phone_e164 } : {}),
      ...(input.instructions ? { instructions: input.instructions } : {}),
      caller_context_fields: callerContextFields,
    },
    confirmation: {
      destination: contact
        ? `${contact.display_name} (${contact.phone_e164})`
        : input.to_phone_e164!,
      callingTemplate: callingTemplate.name,
      callerProfile: callerProfile.display_name,
      voice:
        input.voice_id ??
        callingTemplate.active_voice_name ??
        "calling template default",
      balance,
    },
  };
}

function confirmationMessage(
  action: ConfirmationAction,
  prepared: PreparedCall,
  schedule?: Pick<ScheduleCallInput, "scheduled_for" | "timezone">,
): string {
  const { balance } = prepared.confirmation;
  const timing = schedule
    ? ` at ${schedule.scheduled_for} (${schedule.timezone})`
    : " now";
  return [
    `Confirm the outbound call${timing}.`,
    `Destination: ${prepared.confirmation.destination}.`,
    `Calling template: ${prepared.confirmation.callingTemplate}.`,
    `Caller profile: ${prepared.confirmation.callerProfile}.`,
    `Voice: ${prepared.confirmation.voice}.`,
    `Instructions: ${prepared.body.instructions ?? "none"}.`,
    `Caller context fields: ${prepared.body.caller_context_fields.join(", ") || "none"}.`,
    `Credit balance: ${balance.balance_cents} ${balance.currency} cents; ${balance.reserved_cents} cents already reserved; ${balance.available_cents} cents currently available.`,
    "Callperator will reserve credit for the configured maximum call length; the final charge depends on the completed call.",
    action === "place_call"
      ? "Set confirm to true to place this call."
      : "Set confirm to true to schedule this call.",
  ].join("\n");
}

async function requireConfirmation(
  action: ConfirmationAction,
  normalizedArguments: unknown,
  message: string,
  context: ServerContext,
  codec: ReturnType<typeof createRequestStateCodec<ConfirmationState>>,
  protocolEra: "legacy" | "modern",
  confirmationToken?: string,
): Promise<
  | { kind: "input_required"; result: InputRequiredResult }
  | { kind: "confirmation_required"; token: string; message: string }
  | { kind: "declined" }
  | { kind: "confirmed"; idempotencyKey: string }
> {
  const hash = argumentsHash(normalizedArguments);
  let state = context.mcpReq.requestState<ConfirmationState>();
  if (confirmationToken) {
    try {
      state = await codec.verify(confirmationToken, context);
    } catch {
      throw new McpToolError(
        "invalid_confirmation",
        "The confirmation token is invalid or expired",
      );
    }
  }
  if (!state) {
    const token = await codec.mint(
      {
        action,
        arguments_hash: hash,
        idempotency_key: randomUUID(),
      },
      context,
    );
    if (protocolEra === "legacy") {
      return {
        kind: "confirmation_required",
        token,
        message,
      };
    }
    return {
      kind: "input_required",
      result: inputRequired({
        inputRequests: {
          confirm: inputRequired.elicit({
            message,
            requestedSchema: ConfirmationSchema,
          }),
        },
        requestState: token,
      }),
    };
  }

  if (
    state.action !== action ||
    state.arguments_hash !== hash ||
    typeof state.idempotency_key !== "string" ||
    state.idempotency_key.length === 0
  ) {
    throw new McpToolError(
      "invalid_confirmation",
      "The confirmed call details do not match the current request",
    );
  }

  if (confirmationToken) {
    return { kind: "confirmed", idempotencyKey: state.idempotency_key };
  }

  const content = acceptedContent<{ confirm?: unknown }>(
    context.mcpReq.inputResponses,
    "confirm",
  );
  if (!content) return { kind: "declined" };
  const confirmation = ConfirmationSchema.safeParse(content);
  if (!confirmation.success) {
    throw new McpToolError(
      "invalid_confirmation",
      "The confirmation response was invalid",
    );
  }
  if (!confirmation.data.confirm) return { kind: "declined" };
  return { kind: "confirmed", idempotencyKey: state.idempotency_key };
}

export function createCallperatorMcpServer(
  authInfo: AuthInfo | undefined,
  dependencies: McpServerDependencies,
): McpServer {
  const userId = authInfo?.extra?.userId;
  if (
    !authInfo ||
    typeof userId !== "string" ||
    userId.length === 0 ||
    typeof authInfo.token !== "string" ||
    authInfo.token.length === 0
  ) {
    throw new Error("Authenticated user context is required");
  }

  const codec = createRequestStateCodec<ConfirmationState>({
    key: dependencies.requestStateSecret,
    ttlSeconds: 600,
    bind: (context) =>
      `${context.mcpReq.method}\0${userId}\0${authInfo.clientId}`,
  });
  const client = new CallperatorBackendClient(
    dependencies.backendApiUrl,
    authInfo.token,
    dependencies.fetch,
  );
  const server = new McpServer(
    { name: "callperator", version: "0.1.0" },
    {
      requestState: { verify: codec.verify },
      inputRequired: { maxRounds: 2, roundTimeoutMs: 600_000 },
    },
  );

  server.registerTool(
    "whoami",
    {
      title: "Authenticated identity",
      description:
        "Return the authenticated Callperator user ID and OAuth client ID.",
      inputSchema: z.object({}),
      outputSchema: IdentitySchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: false,
      },
    },
    async () => {
      const identity = { user_id: userId, client_id: authInfo.clientId };
      return result(identity);
    },
  );

  server.registerTool(
    "list_contacts",
    {
      title: "List contacts",
      description:
        "List contacts owned by the authenticated user. Use returned contact IDs when placing calls.",
      inputSchema: PaginationInputSchema.extend({
        search: z.string().trim().min(1).optional(),
        sort: z.enum(["name", "recent"]).default("name"),
      }),
      outputSchema: ContactListSchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: true,
      },
    },
    async ({ limit, offset, search, sort }, context) =>
      runTool(async () => {
        const value = await client.request("/v1/contacts", {
          query: { limit, offset, search, sort },
          signal: context.mcpReq.signal,
        });
        return result(ContactListSchema.parse(value));
      }),
  );

  server.registerTool(
    "get_contact",
    {
      title: "Get contact",
      description: "Get one contact owned by the authenticated user.",
      inputSchema: z.object({ contact_id: UuidSchema }),
      outputSchema: ContactSchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: true,
      },
    },
    async ({ contact_id }, context) =>
      runTool(async () => {
        const value = await client.request(`/v1/contacts/${contact_id}`, {
          signal: context.mcpReq.signal,
        });
        return result(ContactSchema.parse(value));
      }),
  );

  server.registerTool(
    "list_calls",
    {
      title: "List calls",
      description:
        "List the authenticated user's calls, optionally filtered by status or phone digits.",
      inputSchema: PaginationInputSchema.extend({
        status: z
          .enum([
            "scheduled",
            "queued",
            "starting",
            "ringing",
            "active",
            "completed",
            "failed",
            "canceled",
          ])
          .optional(),
        phone: z.string().trim().min(1).max(32).optional(),
      }),
      outputSchema: CallListSchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: true,
      },
    },
    async ({ limit, offset, status, phone }, context) =>
      runTool(async () => {
        const value = await client.request("/v1/calls", {
          query: { limit, offset, status, phone },
          signal: context.mcpReq.signal,
        });
        return result(CallListSchema.parse(value));
      }),
  );

  server.registerTool(
    "get_call",
    {
      title: "Get call",
      description:
        "Get a call with its available transcript, analysis, and recording metadata.",
      inputSchema: z.object({ call_id: UuidSchema }),
      outputSchema: CallDetailSchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: true,
      },
    },
    async ({ call_id }, context) =>
      runTool(async () => {
        const value = await client.request(`/v1/calls/${call_id}`, {
          signal: context.mcpReq.signal,
        });
        return result(CallDetailSchema.parse(value));
      }),
  );

  server.registerTool(
    "get_credit_balance",
    {
      title: "Get credit balance",
      description:
        "Return the authenticated user's total, reserved, and currently available call credit in cents.",
      inputSchema: z.object({}),
      outputSchema: CreditBalanceSchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: true,
      },
    },
    async (_input, context) =>
      runTool(async () => {
        const value = BackendCreditSchema.parse(
          await client.request("/v1/billing/credits", {
            signal: context.mcpReq.signal,
          }),
        );
        return result({
          ...value,
          available_cents: value.balance_cents - value.reserved_cents,
        });
      }),
  );

  server.registerTool(
    "list_caller_profiles",
    {
      title: "List caller profiles",
      description:
        "List caller identities available to the authenticated user. A profile ID is required to place a call.",
      inputSchema: z.object({}),
      outputSchema: CallerProfileListSchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: true,
      },
    },
    async (_input, context) =>
      runTool(async () => {
        const value = await client.request("/v1/caller-profiles", {
          signal: context.mcpReq.signal,
        });
        return result(CallerProfileListSchema.parse(value));
      }),
  );

  server.registerTool(
    "list_calling_templates",
    {
      title: "List calling templates",
      description:
        "List calling templates available to the authenticated user. A template ID is required to place a call.",
      inputSchema: z.object({}),
      outputSchema: CallingTemplateListSchema,
      annotations: {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: true,
      },
    },
    async (_input, context) =>
      runTool(async () => {
        const value = await client.request("/v1/agents", {
          signal: context.mcpReq.signal,
        });
        return result(CallingTemplateListSchema.parse(value));
      }),
  );

  server.registerTool(
    "place_call",
    {
      title: "Place outbound call",
      description:
        "Prepare an immediate outbound call, ask the user to confirm its exact details, then queue it. On clients without interactive elicitation, the first call returns a confirmation_token; only after explicit user approval, call this tool again with unchanged details and that token. This tool never overrides do-not-call status.",
      inputSchema: PlaceCallInputSchema,
      outputSchema: PlaceCallToolResultSchema,
      annotations: {
        readOnlyHint: false,
        destructiveHint: false,
        idempotentHint: false,
        openWorldHint: true,
      },
    },
    async (input, context) =>
      runTool(async () => {
        const prepared = await prepareCall(
          client,
          input,
          context.mcpReq.signal,
        );
        const confirmation = await requireConfirmation(
          "place_call",
          {
            call: prepared.body,
            destination: prepared.confirmation.destination,
            calling_template: prepared.confirmation.callingTemplate,
            caller_profile: prepared.confirmation.callerProfile,
            voice: prepared.confirmation.voice,
          },
          confirmationMessage("place_call", prepared),
          context,
          codec,
          dependencies.protocolEra,
          input.confirmation_token,
        );
        if (confirmation.kind === "input_required") return confirmation.result;
        if (confirmation.kind === "confirmation_required") {
          return result({
            executed: false,
            reason: "confirmation_required" as const,
            confirmation_token: confirmation.token,
            confirmation_message: confirmation.message,
          });
        }
        if (confirmation.kind === "declined") {
          return result({ executed: false, reason: "not_confirmed" as const });
        }
        const call = CallSchema.parse(
          await client.request("/v1/calls", {
            method: "POST",
            body: prepared.body,
            idempotencyKey: confirmation.idempotencyKey,
            signal: context.mcpReq.signal,
          }),
        );
        return result({ executed: true, call });
      }),
  );

  server.registerTool(
    "schedule_call",
    {
      title: "Schedule outbound call",
      description:
        "Prepare a future outbound call, ask the user to confirm its exact details, then schedule it. On clients without interactive elicitation, the first call returns a confirmation_token; only after explicit user approval, call this tool again with unchanged details and that token. This tool never overrides do-not-call status.",
      inputSchema: ScheduleCallInputSchema,
      outputSchema: ScheduleCallToolResultSchema,
      annotations: {
        readOnlyHint: false,
        destructiveHint: false,
        idempotentHint: false,
        openWorldHint: true,
      },
    },
    async (input, context) =>
      runTool(async () => {
        ensureScheduleIsValid(input);
        const prepared = await prepareCall(
          client,
          input.call,
          context.mcpReq.signal,
        );
        const body = {
          scheduled_for: input.scheduled_for,
          timezone: input.timezone,
          call: prepared.body,
        };
        const confirmation = await requireConfirmation(
          "schedule_call",
          {
            ...body,
            destination: prepared.confirmation.destination,
            calling_template: prepared.confirmation.callingTemplate,
            caller_profile: prepared.confirmation.callerProfile,
            voice: prepared.confirmation.voice,
          },
          confirmationMessage("schedule_call", prepared, input),
          context,
          codec,
          dependencies.protocolEra,
          input.confirmation_token,
        );
        if (confirmation.kind === "input_required") return confirmation.result;
        if (confirmation.kind === "confirmation_required") {
          return result({
            executed: false,
            reason: "confirmation_required" as const,
            confirmation_token: confirmation.token,
            confirmation_message: confirmation.message,
          });
        }
        if (confirmation.kind === "declined") {
          return result({ executed: false, reason: "not_confirmed" as const });
        }
        const value = ScheduleCallResultSchema.parse(
          await client.request("/v1/schedules", {
            method: "POST",
            body,
            idempotencyKey: confirmation.idempotencyKey,
            signal: context.mcpReq.signal,
          }),
        );
        return result({ executed: true, ...value });
      }),
  );

  server.registerTool(
    "cancel_scheduled_call",
    {
      title: "Cancel scheduled call",
      description:
        "Cancel a pending scheduled call owned by the authenticated user and release its credit reservation.",
      inputSchema: z.object({ schedule_id: UuidSchema }),
      outputSchema: ScheduleCallResultSchema,
      annotations: {
        readOnlyHint: false,
        destructiveHint: true,
        idempotentHint: false,
        openWorldHint: true,
      },
    },
    async ({ schedule_id }, context) =>
      runTool(async () => {
        const value = await client.request(`/v1/schedules/${schedule_id}`, {
          method: "DELETE",
          signal: context.mcpReq.signal,
        });
        return result(ScheduleCallResultSchema.parse(value));
      }),
  );

  return server;
}
