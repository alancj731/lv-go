import * as z from "zod/v4";

export const UuidSchema = z.string().uuid();
export const E164Schema = z
  .string()
  .regex(/^\+[1-9][0-9]{7,14}$/, "must be an E.164 phone number");

const NullableString = z.string().nullable();
const OptionalNullableString = NullableString.optional();

export const PaginationInputSchema = z.object({
  limit: z.number().int().min(1).max(100).default(25),
  offset: z.number().int().min(0).default(0),
});

export const PaginationSchema = z.object({
  limit: z.number().int(),
  offset: z.number().int(),
  has_more: z.boolean().optional(),
});

export const ContactSchema = z.object({
  id: UuidSchema,
  kind: z.enum(["person", "business"]),
  display_name: z.string(),
  phone_e164: E164Schema,
  do_not_call_at: OptionalNullableString,
  business_category: OptionalNullableString,
  description: OptionalNullableString,
  website: OptionalNullableString,
  timezone: OptionalNullableString,
  address_line1: OptionalNullableString,
  address_line2: OptionalNullableString,
  locality: OptionalNullableString,
  region: OptionalNullableString,
  postal_code: OptionalNullableString,
  country_code: OptionalNullableString,
  formatted_address: OptionalNullableString,
  latitude: z.number().nullable().optional(),
  longitude: z.number().nullable().optional(),
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
});

export const ContactListSchema = z.object({
  items: z.array(ContactSchema),
  pagination: PaginationSchema,
});

export const CallSchema = z.object({
  id: UuidSchema,
  agent_version_id: UuidSchema.optional(),
  caller_profile_id: UuidSchema.optional(),
  voice_id: UuidSchema.optional(),
  contact_id: UuidSchema.nullable().optional(),
  scheduled_call_id: UuidSchema.nullable().optional(),
  to_phone_e164: E164Schema,
  from_phone_e164: E164Schema,
  instructions: OptionalNullableString,
  caller_context_fields: z.array(z.string()).optional(),
  status: z.string(),
  scheduled_for: OptionalNullableString,
  dialed_at: OptionalNullableString,
  answered_at: OptionalNullableString,
  human_confirmed_at: OptionalNullableString,
  ended_at: OptionalNullableString,
  duration_seconds: z.number().int().nullable().optional(),
  ring_seconds: z.number().int().nullable().optional(),
  conversation_seconds: z.number().int().nullable().optional(),
  hold_seconds: z.number().int().nullable().optional(),
  hold_count: z.number().int().nullable().optional(),
  billing_policy: z.string().optional(),
  failure_code: OptionalNullableString,
  failure_reason: OptionalNullableString,
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
});

export const CallListSchema = z.object({
  items: z.array(CallSchema),
  pagination: PaginationSchema,
});

export const CallDetailSchema = z.object({
  call: CallSchema,
  transcript: z
    .object({
      schema_version: z.number().int().optional(),
      source: z.string().optional(),
      document: z.unknown(),
      finalized_at: OptionalNullableString,
    })
    .optional(),
  analysis: z
    .object({
      status: z.string(),
      outcome: OptionalNullableString,
      goal_completed: z.boolean().nullable().optional(),
      summary: OptionalNullableString,
      callback_required: z.boolean().optional(),
      do_not_call: z.boolean().optional(),
      analyzed_at: OptionalNullableString,
    })
    .optional(),
  recording: z
    .object({
      status: z.string(),
      mime_type: OptionalNullableString,
      size_bytes: z.number().int().nullable().optional(),
      duration_seconds: z.number().int().nullable().optional(),
    })
    .optional(),
});

export const CreditBalanceSchema = z.object({
  currency: z.string(),
  balance_cents: z.number().int(),
  reserved_cents: z.number().int(),
  available_cents: z.number().int(),
});

export const CallerProfileSchema = z.object({
  id: UuidSchema,
  kind: z.enum(["personal", "business"]),
  display_name: z.string(),
  is_default: z.boolean(),
  legal_name: OptionalNullableString,
  business_name: OptionalNullableString,
  business_category: OptionalNullableString,
  description: OptionalNullableString,
  email: OptionalNullableString,
  callback_phone_e164: OptionalNullableString,
  website: OptionalNullableString,
  preferred_language: z.string(),
  timezone: z.string(),
  default_address_id: UuidSchema.nullable().optional(),
  default_phone_number_id: UuidSchema.nullable().optional(),
});

export const CallerProfileListSchema = z.object({
  items: z.array(CallerProfileSchema),
});

export const CallingTemplateSchema = z.object({
  id: UuidSchema,
  name: z.string(),
  description: OptionalNullableString,
  is_default: z.boolean(),
  template_kind: z.string(),
  active_version_id: UuidSchema,
  active_version_number: z.number().int().nullable().optional(),
  active_voice_name: OptionalNullableString,
  created_at: z.string().optional(),
});

export const CallingTemplateListSchema = z.object({
  items: z.array(CallingTemplateSchema),
});

export const ScheduleSchema = z.object({
  id: UuidSchema,
  scheduled_for: z.string(),
  timezone: z.string(),
  status: z.string(),
  triggered_at: OptionalNullableString,
  canceled_at: OptionalNullableString,
  failure_reason: OptionalNullableString,
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
});

export const ScheduleCallResultSchema = z.object({
  schedule: ScheduleSchema,
  call: CallSchema,
});

export const CallerContextFieldSchema = z.enum([
  "preferred_name",
  "legal_name",
  "date_of_birth",
  "email",
  "callback_phone",
  "address",
  "business_name",
  "business_description",
  "business_website",
]);

export const CallConfigurationSchema = z
  .object({
    calling_template_id: UuidSchema.describe(
      "ID returned by list_calling_templates",
    ),
    caller_profile_id: UuidSchema.describe(
      "ID returned by list_caller_profiles",
    ),
    voice_id: UuidSchema.optional().describe(
      "Optional voice override; omit to use the calling template default",
    ),
    contact_id: UuidSchema.optional().describe(
      "Existing destination returned by list_contacts",
    ),
    to_phone_e164: E164Schema.optional().describe(
      "Direct destination; provide this or contact_id, never both",
    ),
    instructions: z.string().trim().min(1).optional(),
    caller_context_fields: z.array(CallerContextFieldSchema).max(9).optional(),
  })
  .superRefine((value, context) => {
    if (Boolean(value.contact_id) === Boolean(value.to_phone_e164)) {
      context.addIssue({
        code: "custom",
        path: ["contact_id"],
        message: "provide exactly one of contact_id or to_phone_e164",
      });
    }
    if (
      value.caller_context_fields &&
      new Set(value.caller_context_fields).size !==
        value.caller_context_fields.length
    ) {
      context.addIssue({
        code: "custom",
        path: ["caller_context_fields"],
        message: "must not contain duplicates",
      });
    }
  });

export const PlaceCallInputSchema = CallConfigurationSchema.safeExtend({
  confirmation_token: z
    .string()
    .min(1)
    .optional()
    .describe(
      "Signed token returned by the first call after the user explicitly confirms the displayed details",
    ),
});

export const ScheduleCallInputSchema = z.object({
  scheduled_for: z.iso
    .datetime({ offset: true })
    .describe("ISO 8601 time at least one minute in the future"),
  timezone: z.string().trim().min(1).describe("IANA timezone name"),
  call: CallConfigurationSchema,
  confirmation_token: z
    .string()
    .min(1)
    .optional()
    .describe(
      "Signed token returned by the first call after the user explicitly confirms the displayed details",
    ),
});

export const ConfirmationSchema = z.object({ confirm: z.boolean() });

const ConfirmationRequiredResultSchema = z.object({
  executed: z.literal(false),
  reason: z.literal("confirmation_required"),
  confirmation_token: z.string(),
  confirmation_message: z.string(),
});

export const PlaceCallToolResultSchema = z.union([
  ConfirmationRequiredResultSchema,
  z.object({ executed: z.literal(false), reason: z.literal("not_confirmed") }),
  z.object({ executed: z.literal(true), call: CallSchema }),
]);

export const ScheduleCallToolResultSchema = z.union([
  ConfirmationRequiredResultSchema,
  z.object({ executed: z.literal(false), reason: z.literal("not_confirmed") }),
  z.object({
    executed: z.literal(true),
    schedule: ScheduleSchema,
    call: CallSchema,
  }),
]);

export type CallInput = z.infer<typeof CallConfigurationSchema>;
export type ScheduleCallInput = z.infer<typeof ScheduleCallInputSchema>;
