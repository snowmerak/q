export type ApprovalMode = "bypass" | "auto-detection" | "request";
export type RoomMode = "direct" | "group";
export type TurnStatus =
  | "running"
  | "awaiting_approval"
  | "awaiting_user"
  | "completed"
  | "cancelled"
  | "failed";

export interface APIErrorDetail {
  code: string;
  message: string;
  retryable: boolean;
  details?: Record<string, unknown>;
}

export interface APIErrorPayload {
  error: APIErrorDetail;
}

export interface MobileWebConfig {
  enabled: boolean;
  listen_ip: string;
  port: number;
}

export interface GatewayServerConfig {
  enabled: boolean;
  listen_ip: string;
  port: number;
  no_auth: boolean;
  api_key_hashes?: string[];
}

export interface MobileWebStatus {
  enabled: boolean;
  running: boolean;
  listen_ip: string;
  port: number;
  bound_address?: string;
  urls?: string[];
  error?: string;
}

export interface DesktopStatus {
  managed: boolean;
  start_at_login: boolean;
  autostart_error?: string;
}

export type VoiceSendMode = "auto" | "draft";
export type ASRVADMode = "rms" | "silero" | "off";

export interface ASRHealthStatus {
  enabled: boolean;
  voice_send_mode?: VoiceSendMode;
  vad_mode?: ASRVADMode;
  silence_ms?: number;
}

export interface ASRTranscriptionResponse {
  text: string;
  language?: string;
  duration?: number;
  model?: string;
}

export interface ASRModelOption {
  id: string;
  owned_by?: string;
}

export interface ListASRModelsRequest {
  provider_id?: string;
  base_url?: string;
  api_key_env?: string;
}

export interface HealthStatus {
  work_session?: string;
  status: "ready" | "degraded";
  rdb: "ready" | "degraded";
  search: "ready" | "degraded";
  blob: "ready" | "degraded";
  reason?: string;
  ui_mode?: "mobile";
  mobile_web?: MobileWebStatus;
  gateway?: {
    enabled: boolean;
    running: boolean;
    no_auth: boolean;
    urls?: string[];
    error?: string;
  };
  desktop?: DesktopStatus;
  asr?: ASRHealthStatus;
}

export interface ACPCapabilities {
  available_modes?: string[];
  default_mode?: string;
  agent_name?: string;
  agent_version?: string;
}

export interface ModelCapabilities {
  tool_calling?: boolean;
  reasoning?: {
    supported: boolean;
    control?: string;
    supported_efforts?: string[];
    default_effort?: string;
    default_enabled?: boolean;
    mandatory?: boolean;
    supports_max_tokens?: boolean;
  };
  acp?: ACPCapabilities;
}

export interface ModelInfo {
  id: string;
  object?: string;
  owned_by?: string;
  context_length?: number;
  max_output_tokens?: number;
  capabilities?: ModelCapabilities;
}

export interface DecisionModelInfo {
  id: string;
  label: string;
  provider_id: string;
  provider_label: string;
  protocol: string;
  model: string;
  context_window?: number;
}

export interface LLMRolesConfig {
  chat_model?: string;
  chat_reasoning_effort?: string;
  memory_model?: string;
  memory_reasoning_effort?: string;
  recall_planner_model?: string;
}

export interface CodexProviderConfig {
  command?: string;
  args?: string[];
  environment?: Record<string, string>;
  model?: string;
  working_directory?: string;
  base_instructions?: string;
  sandbox?: string;
  approval_policy?: string;
}

export interface ChatGPTProviderConfig {
  app_id?: string;
  app_name?: string;
  directory?: string;
}

export type ACPPermissionPolicy = "inherit" | "allow" | "reject";

export interface ACPProviderConfig {
  command?: string;
  args?: string[];
  environment?: Record<string, string>;
  working_directory?: string;
  model?: string;
  mode?: string;
  permission_policy?: ACPPermissionPolicy | "";
  init_timeout?: string;
}

export interface ModelMetadataConfig {
  context_length?: number;
  max_output_tokens?: number;
  capabilities?: ModelCapabilities;
}

export interface ModelSamplingConfig {
  temperature?: number;
  top_p?: number;
  top_k?: number;
  min_p?: number;
  repetition_penalty?: number;
  presence_penalty?: number;
  frequency_penalty?: number;
}

export interface ModelBehaviorConfig {
  output_limit?: number;
  output_token_field?: "" | "max_tokens";
  allow_missing_finish_reason?: boolean;
  sampling?: ModelSamplingConfig;
}

export interface ProviderSummary {
  id: string;
  type: string;
  prefix: string;
  enabled: boolean;
}

export interface ProviderConfig extends ProviderSummary {
  kind?: string;
  base_url?: string;
  api_key?: string;
  api_key_env?: string;
  headers?: Record<string, string>;
  body?: Record<string, unknown>;
  forward_headers?: string[];
  forward_response_headers?: string[];
  models?: string[];
  model_filter_regex?: string;
  model_metadata?: Record<string, ModelMetadataConfig>;
  codex?: CodexProviderConfig;
  chatgpt?: ChatGPTProviderConfig;
  acp?: ACPProviderConfig;
}

export interface DecisionProviderConfig {
  id: string;
  label?: string;
  protocol: "openai" | "jev" | "gemini";
  base_url: string;
  api_key_env?: string;
  model_filter_regex?: string;
  timeout_ms?: number;
}

export interface DecisionModelConfig {
  id: string;
  label?: string;
  provider_id: string;
  model: string;
  context_window?: number;
}

export interface OpenSearchConfig {
  endpoint?: string;
  index_prefix?: string;
  username?: string;
  password_env?: string;
  bearer_token_env?: string;
  timeout_ms?: number;
}

export interface S3Config {
  endpoint?: string;
  bucket?: string;
  region?: string;
  access_key_env?: string;
  secret_key_env?: string;
}

export interface LoomGCConfig {
  disabled?: boolean;
  trigger_ratio?: number;
  target_ratio?: number;
  grace_hours?: number;
}

export interface LoomStats {
  artifacts: number;
  blobs: number;
  bytes: number;
  max_store_bytes: number;
  pinned_artifacts: number;
}

export interface LoomGCResult {
  before: LoomStats;
  after: LoomStats;
  artifacts_removed: number;
  blobs_removed: number;
  bytes_reclaimed: number;
  dry_run: boolean;
}

export type MCPAuth = {
  type: "none" | "bearer" | "basic" | "headers" | "oauth";
  source?: "env" | "keyring";
  token_env?: string;
  username_env?: string;
  password_env?: string;
  headers_env?: Record<string, string>;
  header_names?: string[];
  issuer?: string;
  client_id?: string;
};

export interface MCPStatus {
  id: string;
  transport: string;
  auth: string;
  state: string;
  tools: number;
  memory_only?: boolean;
  scopes?: string[];
  issuers?: string[];
  error?: string;
}

export interface MCPServerConfig {
  auth?: MCPAuth;
  id: string;
  transport: "stdio" | "http";
  enabled: boolean;
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  url?: string;
}

export interface ModelCandidateConfig {
  model: string;
  timeout?: string;
  reasoning_effort?: string;
}

export interface ConfigView {
  version: number;
  server: {
    listen: string;
    open_browser: boolean;
    start_at_login?: boolean;
    mobile_web: MobileWebConfig;
    gateway?: GatewayServerConfig;
    cors_origins?: string[];
  };
  storage: {
    rdb: { driver: string; sqlite_path?: string; dsn_env?: string };
    search: { driver: string; opensearch?: OpenSearchConfig };
    blob: {
      driver: string;
      max_upload_bytes?: number;
      loom_max_artifact_bytes?: number;
      loom_max_store_bytes?: number;
      loom_gc?: LoomGCConfig;
      s3?: S3Config;
    };
  };
  llm: {
    model_cache_refresh_interval?: string;
    model_cache_refresh_timeout?: string;
    providers: ProviderConfig[];
    roles: LLMRolesConfig;
    model_behaviors?: Record<string, ModelBehaviorConfig>;
    model_groups?: Record<string, { candidates: ModelCandidateConfig[] }>;
  };
  decisions: {
    providers: DecisionProviderConfig[];
    models: DecisionModelConfig[];
    default_model_id?: string;
  };
  embeddings: {
    enabled: boolean;
    provider_id?: string;
    base_url?: string;
    api_key_env?: string;
    model?: string;
    revision?: string;
    dimensions?: number;
    query_prefix?: string;
    document_prefix?: string;
    timeout_ms?: number;
  };
  asr?: {
    enabled: boolean;
    provider_id?: string;
    base_url?: string;
    api_key_env?: string;
    model?: string;
    language?: string;
    prompt?: string;
    timeout_ms?: number;
    voice_send_mode?: VoiceSendMode;
    vad_mode?: ASRVADMode;
    silence_ms?: number;
  };
  tools: {
    approval_mode: ApprovalMode;
    tool_overrides?: Record<string, ApprovalMode>;
    allowed_roots?: string[];
    command_timeout_ms?: number;
    max_tool_rounds?: number;
    browser_control: {
      enabled: boolean;
      preferred: "cdp-q-driver" | "ego-browser";
      drivers?: Record<string, { command?: string; args?: string[] }>;
    };
    mcp_servers?: MCPServerConfig[];
  };
}

export interface PersonaCharacterProfile {
  first_impression?: string;
  settings?: string;
}

export interface Persona {
  id: string;
  name: string;
  description?: string;
  avatar_artifact_id?: string;
  character_profiles?: Record<string, PersonaCharacterProfile>;
  is_default: boolean;
  version: number;
  created_at: number;
  updated_at: number;
}

export interface PersonaInput {
  name: string;
  description?: string;
  avatar_artifact_id?: string;
  character_profiles?: Record<string, PersonaCharacterProfile>;
  is_default?: boolean;
}

export interface PersonaPatch {
  expected_version: number;
  name?: string;
  description?: string;
  avatar_artifact_id?: string;
  character_profiles?: Record<string, PersonaCharacterProfile>;
  is_default?: boolean;
}

export interface ActorAffect {
  valence: number;
  activation: number;
  stressed: boolean;
}

export interface Relationship {
  valence: number;
  activation: number;
  trust: number;
  stressed: boolean;
}

export interface ModelPrefs {
  chat_model?: string;
  memory_model?: string;
  recall_planner_model?: string;
  decision_model?: string;
  reasoning_effort?: string;
  acp_mode?: string;
  memory_reasoning_effort?: string;
  context_window_override?: number;
}

export type GoalHorizon = "long" | "medium";
export type GoalStatus = "active" | "cleared";

export interface InitialGoals {
  long?: string[];
  medium?: string[];
}

export interface CharacterGoal {
  id: string;
  horizon: GoalHorizon;
  text: string;
  status: GoalStatus;
  created_at: number;
  cleared_at?: number;
}

export type CharacterToolAccess =
  | { mode: "all" }
  | { mode: "selected"; tools?: string[] };

export interface ToolSummary {
  name: string;
  description: string;
  source: "builtin" | "mcp" | "browser" | "subagent";
}

export interface Character {
  id: string;
  name: string;
  role?: string;
  avatar_artifact_id?: string;
  personality?: string;
  background?: string;
  appearance?: string;
  initial_values?: string[];
  initial_goals?: InitialGoals;
  values?: CharacterValue[];
  values_revision?: number;
  initial_state?: {
    self?: ActorAffect;
    relationships?: Record<string, Relationship>;
  };
  model_prefs?: ModelPrefs;
  approval_policy_override?: ApprovalMode;
  tool_access?: CharacterToolAccess;
  version: number;
  created_at: number;
  updated_at: number;
}

export interface CharacterInput {
  name: string;
  role?: string;
  avatar_artifact_id?: string;
  personality?: string;
  background?: string;
  appearance?: string;
  initial_values?: string[];
  initial_goals?: InitialGoals;
  initial_state?: Character["initial_state"];
  model_prefs?: ModelPrefs;
  approval_policy_override?: ApprovalMode;
  tool_access?: CharacterToolAccess;
}

export interface CharacterPatch extends Partial<CharacterInput> {
  expected_version: number;
}

export interface CharacterValue {
  id: string;
  text: string;
}

export interface ActorState {
  self: ActorAffect;
  state_updated_at?: number;
  relationships?: Record<string, Relationship>;
  relationships_updated_at?: Record<string, number>;
  compressed_memo?: string;
  compacted_through_seq?: number;
  values?: CharacterValue[];
  values_revision: number;
  goals?: CharacterGoal[];
  goals_revision?: number;
}

export interface Room {
  id: string;
  title: string;
  mode: RoomMode;
  persona_id: string;
  persona_snapshot: Persona;
  approval_mode_override?: ApprovalMode;
  model_overrides?: ModelPrefs;
  max_turns_per_input: number;
  work_dir?: string;
  context_version: number;
  version: number;
  created_at: number;
  updated_at: number;
}

export interface RoomMember {
  room_id: string;
  character_id: string;
  character_snapshot: Character;
  base_speed: number;
  actor_state: ActorState;
  active: boolean;
  joined_at: number;
}

export interface Turn {
  id: string;
  room_id: string;
  request_id: string;
  input_hash: string;
  status: TurnStatus;
  error_code?: string;
  error_message?: string;
  created_at: number;
  updated_at: number;
  completed_at?: number;
}

export interface RoomSummary {
  room: Room;
  members: RoomMember[];
}

export interface ToolInvocation {
  id: string;
  turn_id: string;
  room_id: string;
  actor_id: string;
  call_id: string;
  tool_name: string;
  tool_source: "builtin" | "mcp" | "browser" | "subagent";
  args_json: string;
  gate_mode: ApprovalMode;
  decision_reason?: string;
  status:
    | "pending_approval"
    | "approved"
    | "rejected"
    | "running"
    | "completed"
    | "failed"
    | "cancelled";
  result_summary?: string;
  artifact_id?: string;
  error_message?: string;
  created_at: number;
  updated_at: number;
}

export interface UserQuestion {
  id: string;
  turn_id: string;
  room_id: string;
  actor_id: string;
  prompt: string;
  choices?: string[];
  allow_freeform: boolean;
  status: "pending" | "answered" | "cancelled";
  answer_text?: string;
  created_at: number;
  answered_at?: number;
}

export interface KnowledgeDoc {
  id: string;
  scope: string;
  title: string;
  source_uri?: string;
  media_type: string;
  content: string;
  content_sha256: string;
  revision: number;
  status: string;
  created_at: number;
  updated_at: number;
}

export interface KnowledgeHit {
  chunk_id: string;
  doc_id: string;
  doc_title: string;
  scope: string;
  doc_revision: number;
  chunk_ordinal: number;
  char_offset: number;
  text: string;
  score: number;
}

export interface SkillSummary {
  name: string;
  description: string;
  path: string;
}

export interface ArtifactReadResponse {
  artifact: {
    id: string;
    kind: string;
    media_type: string;
    byte_size: number;
    sha256: string;
    created_at: number;
  };
  content: string;
  truncated: boolean;
}

export interface RoomChangedFile {
  path: string;
  index: string;
  worktree: string;
}

export interface RoomFileChangesResponse {
  state: "ready" | "no_work_dir" | "missing_work_dir" | "not_repository" | "git_unavailable";
  files: RoomChangedFile[];
  truncated: boolean;
}

export interface RoomFilePatch {
  staged: string;
  unstaged: string;
  truncated: boolean;
}

export interface RoomDetail {
  room: Room;
  members: RoomMember[];
  turns: Turn[];
  pending_approvals: ToolInvocation[];
  pending_questions: UserQuestion[];
  active_tool_invocations?: ToolInvocation[];
  active_turn: boolean;
}

export interface CompactRoomMemberResult {
  character_id: string;
  character_name: string;
  compacted: boolean;
  compacted_through_seq: number;
  error?: string;
}

export interface CompactRoomResponse {
  results: CompactRoomMemberResult[];
}

export interface UsageTotals {
  calls: number;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
}

export interface UsageCategoryBucket extends UsageTotals {
  category: string;
}

export interface UsageModelBucket extends UsageTotals {
  model: string;
}

export interface UsageRoomBucket extends UsageTotals {
  room_id: string;
  room_title?: string;
}

export interface UsageSummary {
  room_id?: string;
  totals: UsageTotals;
  by_category: UsageCategoryBucket[];
  by_model: UsageModelBucket[];
  by_room?: UsageRoomBucket[];
}

export interface MessageBubble {
  id: string;
  room_id: string;
  turn_id: string;
  seq: number;
  role: "user" | "character" | "system";
  author_id: string;
  author_name: string;
  content: string;
  observed_by: string[];
  location_tag?: string;
  metadata_json?: string;
  created_at: number;
}

export interface MemoryRecord {
  id: string;
  room_id: string;
  owner_id: string;
  source_turn_id?: string;
  kind: "episodic" | "fact" | "value_history";
  content: string;
  observed_by: string[];
  occurred_at: number;
  pinned: boolean;
  status: string;
  revision: number;
  created_at: number;
}

export interface RoomMemoriesResponse {
  memories: MemoryRecord[];
  values: Record<string, CharacterValue[]>;
  values_revision: Record<string, number>;
}

export interface SSEEvent {
  id?: string;
  event: string;
  data: unknown;
}

export interface FSDirectoryRoot {
  label: string;
  path: string;
}

export interface FSBreadcrumb {
  label: string;
  path: string;
}

export interface FSDirectoryEntry {
  name: string;
  path: string;
  hidden: boolean;
}

export interface FSDirectoryListResponse {
  current_path: string;
  parent_path?: string;
  separator: string;
  restricted_to_allowed_roots: boolean;
  roots: FSDirectoryRoot[];
  breadcrumbs: FSBreadcrumb[];
  entries: FSDirectoryEntry[];
  truncated: boolean;
}
