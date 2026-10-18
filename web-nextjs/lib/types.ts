export type ListResponse<T> = {
  items: T[];
  pagination?: {
    limit: number;
    offset: number;
    has_more?: boolean;
  };
};

export type AdminUser = {
  id: string;
  email: string;
  preferred_name: string | null;
  legal_first_name: string | null;
  legal_last_name: string | null;
  status: string;
  created_at: string;
};

export type Agent = {
  id: string;
  is_default: boolean;
  name: string;
  description: string | null;
  active_version_id: string;
  active_version_number?: number;
  active_voice_name?: string | null;
  created_at: string;
  template_kind: 'custom' | 'restaurant_booking';
};

export type AgentVersion = {
  id: string;
  agent_id: string;
  version_number: number;
  system_prompt: string;
  first_message: string | null;
  language: string;
  max_call_seconds: number;
  max_hold_seconds: number;
  allow_voicemail: boolean;
  allow_transfer: boolean;
  allow_alternative_time: boolean;
  llm_provider: string;
  llm_model: string;
  stt_provider: string;
  stt_model: string;
  tts_provider: string;
  tts_model: string;
  default_voice_id: string;
  published_at: string;
};

export type AgentDetail = { agent: Agent; versions: AgentVersion[] };

export type Voice = {
  id: string;
  provider: string;
  provider_voice_id: string;
  display_name: string;
  description: string | null;
  supported_locales: string[];
  /** Provider labels — gender, age, accent, use case. Drives the voice filters. */
  style_tags: string[];
  compatible_models: string[];
  /** Provider-hosted sample clip. Null when the sync found no preview for the voice. */
  preview_url: string | null;
};

export type Contact = {
  id: string;
  kind: 'person' | 'business';
  display_name: string;
  phone_e164: string;
  do_not_call_at: string | null;
  // PATCH /v1/contacts/{id} replaces every column, so an edit has to send these back untouched or
  // it silently clears them. The API returns the full row; this UI just never edits these.
  business_category?: string | null;
  description?: string | null;
  website?: string | null;
  timezone?: string | null;
  address_line1?: string | null;
  address_line2?: string | null;
  locality?: string | null;
  region?: string | null;
  postal_code?: string | null;
  country_code?: string | null;
  formatted_address?: string | null;
  latitude?: number | null;
  longitude?: number | null;
};

export type CallerProfile = {
  id: string;
  kind: 'personal' | 'business';
  display_name: string;
  is_default: boolean;
  legal_name: string | null;
  business_name: string | null;
  business_category: string | null;
  description: string | null;
  email: string | null;
  callback_phone_e164: string | null;
  website: string | null;
  preferred_language: string;
  timezone: string;
  default_address_id: string | null;
  default_phone_number_id: string | null;
};

export type PhoneNumber = {
  id: string;
  phone_e164: string;
  label: string | null;
  status: string;
};

export type Call = {
  id: string;
  status: string;
  to_phone_e164: string;
  from_phone_e164: string;
  instructions: string | null;
  scheduled_call_id: string | null;
  scheduled_for: string | null;
  dialed_at: string | null;
  answered_at: string | null;
  human_confirmed_at: string | null;
  billing_policy: 'connected' | 'confirmed_human';
  ended_at: string | null;
  duration_seconds: number | null;
  conversation_seconds: number | null;
  failure_code: string | null;
  failure_reason: string | null;
  created_at: string;
};

export type TranscriptMessage = {
  role: 'user' | 'assistant';
  text: string;
  timestamp_ms: number;
};

export type CallRecording = {
  status: string;
  mime_type: string | null;
  duration_seconds: number | null;
  size_bytes: number | null;
};

/** Short-lived Supabase Storage download link; recordings are never public. */
export type CallRecordingLink = {
  url: string;
  expires_in: number;
  mime_type: string | null;
  duration_seconds: number | null;
  size_bytes: number | null;
};

export type CallDetail = {
  call: Call;
  transcript?: { document: string; finalized_at: string | null };
  analysis?: { summary: string | null; outcome: string | null; status: string };
  recording?: CallRecording;
};

export type PlatformSettings = {
  recording_url_ttl_seconds: number;
  llm_provider: 'openrouter';
  voice_llm_model: string;
  analyze_llm_model: string;
  stt_model: string;
  tts_model: string;
  max_call_seconds: number;
  max_hold_seconds: number;
  updated_at: string;
};

export type ModelVerification = {
  valid: boolean;
  model: string;
  resolved_model: string;
  display_name: string;
};

export type ModelSuggestion = {
  id: string;
  name: string;
};

export type ModelSearchResults = {
  models: ModelSuggestion[];
};

export type CreditAccount = {
  currency: string;
  balance_cents: number;
  reserved_cents: number;
};

export type CreditLedgerEntry = {
  id: string;
  entry_type: 'purchase' | 'coupon_grant' | 'call_debit' | 'refund' | 'adjustment';
  amount_cents: number;
  balance_after_cents: number;
  created_at: string;
  // Present only on `usage` history rows.
  to_phone_e164?: string | null;
  billable_seconds?: number | null;
};

export type CreditCheckout = {
  checkout_session_id: string;
  checkout_url: string;
};
