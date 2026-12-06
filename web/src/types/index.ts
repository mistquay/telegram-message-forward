// API 响应类型，与后端 internal/api/dto 对应。

export interface ApiList<T> {
  data: T[]
  total?: number
}

export interface ApiItem<T> {
  data: T
}

export interface ApiPage<T> {
  data: T[]
  total: number
}

export interface CursorPage<T> {
  data: T[]
  has_more: boolean
  next_cursor: number
}

export interface Proxy {
  type?: string
  addr?: string
  username?: string
  has_password: boolean
}

export interface Account {
  id: number
  name: string
  phone_number: string
  telegram_app_id?: number
  proxy_id?: number
  app_id: number
  status: string
  proxy: Proxy
  last_login_at?: string
  last_error?: string
  created_at: string
  updated_at: string
}

export interface MediaCapability {
  type: string
  supported: boolean
  max_size_mb?: number
  supports_public_url: boolean
  requires_upload: boolean
  supports_binary: boolean
  delivery_mode?: string
  fallback?: string
}

export interface Capabilities {
  supports_text: boolean
  supports_markdown: boolean
  supports_html: boolean
  supports_image: boolean
  supports_file: boolean
  supports_audio: boolean
  supports_video: boolean
  max_text_length?: number
  max_text_bytes?: Record<string, number>
  max_file_size_mb?: number
  max_media_items?: number
  media?: MediaCapability[]
  notes?: string[]
}

export type FieldType =
  | 'text'
  | 'password'
  | 'textarea'
  | 'number'
  | 'boolean'
  | 'select'
  | 'multi_select'
  | 'string_list'
  | 'key_value'

export interface FieldOption {
  label: string
  value: string
}

export interface FieldSpec {
  key: string
  label: string
  type: FieldType
  required?: boolean
  secret?: boolean
  default?: unknown
  placeholder?: string
  help?: string
  options?: FieldOption[]
  min?: number
  max?: number
}

export interface SinkDescriptor {
  type: string
  label: string
  description?: string
  config_fields: FieldSpec[]
  secret_field?: FieldSpec
  capabilities: Capabilities
}

export interface SinkTestResult {
  success: boolean
  error?: string
  response_summary?: unknown
}

export interface Sink {
  id: number
  type: string
  name: string
  enabled: boolean
  config: Record<string, unknown>
  capabilities: Capabilities
  observability: {
    last_test_at?: string
    last_test_success: boolean
    last_test_error?: string
    recent_failure?: string
    delivery_total_24h: number
    delivery_success_24h: number
    success_rate_24h: number
  }
  has_secret: boolean
  created_at: string
  updated_at: string
}

export interface Source {
  id: number
  type: string
  account_id: number
  peer_type: string
  peer_id: number
  name: string
  username?: string
  enabled: boolean
  config: Record<string, unknown>
  last_message_id: number
  last_synced_at?: string
  runner_status?: string
  runner_subscriptions?: number
  runner_recent_message_at?: string
  runner_last_error?: string
  created_at: string
  updated_at: string
}

export interface SyncedPeer {
  peer_type: string
  peer_kind: string
  peer_id: number
  name: string
  username?: string
  display_type: string
  is_bot: boolean
  is_channel: boolean
  is_supergroup: boolean
  is_forum: boolean
  flags?: string[]
  cached?: boolean
}

export interface Template {
  id: number
  name: string
  format: string
  content: string
  created_at: string
  updated_at: string
}

export interface TemplatePreview {
  format: string
  text: string
}

import type { FilterStats, DecisionRecord, NodeDecision } from './filter'
export * from './filter'

export interface ConditionConfig {
  type: string
  config: Record<string, unknown>
  negate?: boolean
  children?: ConditionConfig[]
}

export interface ProcessorConfig {
  type: string
  config: Record<string, unknown>
}

export interface RuleItemDescriptor {
  type: string
  label: string
  description?: string
  fields: FieldSpec[]
}

export interface RuleMeta {
  conditions: RuleItemDescriptor[]
  processors: RuleItemDescriptor[]
}

export interface RuleTarget {
  sink_id: number
  template_id?: number
}

export interface LinearFlow {
  id: number
  name: string
  enabled: boolean
  priority: number
  filter_ids: number[]
  conditions: ConditionConfig[]
  processors: ProcessorConfig[]
  stop_on_match: boolean
  source_ids: number[]
  targets: RuleTarget[]
  created_at: string
  updated_at: string
}

export type FlowNodeType = 'source' | 'filter' | 'processor' | 'target'

export interface FlowNodeConfig {
  filter_ids?: number[]
  conditions?: ConditionConfig[]
  processors?: ProcessorConfig[]
}

export interface FlowNode {
  id: number
  type: FlowNodeType
  ref_id?: number
  config: FlowNodeConfig
  template_id?: number
  pos_x: number
  pos_y: number
}

export interface FlowEdge {
  id: number
  from_node_id: number
  to_node_id: number
}

export interface Flow {
  id: number
  name: string
  enabled: boolean
  priority: number
  stop_on_match: boolean
  nodes: FlowNode[]
  edges: FlowEdge[]
  created_at: string
  updated_at: string
}

export type FlowRequest = Pick<Flow, 'name' | 'enabled' | 'priority' | 'stop_on_match' | 'nodes' | 'edges'>

export interface Filter {
  revision?: number
  stats?: FilterStats
  id: number
  name: string
  description: string
  conditions: ConditionConfig[]
  created_at: string
  updated_at: string
}

export type FilterRequest = Pick<Filter, 'name' | 'description' | 'conditions' | 'revision'>

export interface Delivery {
  id: number
  message_id: number
  origin_type?: string
  origin_id?: number
  origin_node_id?: number
  engine_name?: string
  sink_id: number
  template_id?: number
  status: string
  attempt_count: number
  max_attempts: number
  next_retry_at?: string
  last_error?: string
  last_error_readable?: string
  message_text?: string
  message_type?: string
  sender_name?: string
  source_name?: string
  source_username?: string
  source_peer_type?: string
  sink_name?: string
  sink_type?: string
  flow_name?: string
  template_name?: string
  attempts?: DeliveryAttempt[]
  created_at: string
  updated_at: string
}

export interface DeliveryAttempt {
  id: number
  delivery_task_id: number
  attempt_no: number
  status: string
  request_summary?: unknown
  response_summary?: unknown
  error?: string
  error_readable?: string
  started_at?: string
  finished_at?: string
  created_at: string
}

export interface DashboardFailureBucket {
  key: string
  label: string
  count: number
}

export interface DashboardSetupStatus {
  has_telegram_app: boolean
  has_active_account: boolean
  has_enabled_source: boolean
  has_enabled_sink: boolean
  has_enabled_flow: boolean
  has_media_public_url: boolean
  media_url_recommended: boolean
}

export interface DashboardTrendPoint {
  hour: string
  total: number
  success: number
  failed: number
}

export interface DashboardAccountIssue {
  account_id: number
  name: string
  // unauthorized：登录已失效；error：监听异常（自动重试中）或账号状态异常。
  kind: 'unauthorized' | 'error'
  message: string
  source_count: number
}

export interface DashboardSummary {
  since_hours: number
  window_total: number
  resources: {
    accounts: number
    sources: number
    sinks: number
    flows: number
  }
  status: Record<string, number>
  queue: {
    pending: number
    processing: number
    retrying: number
  }
  top_failures: {
    sink: DashboardFailureBucket[]
    flow: DashboardFailureBucket[]
    source: DashboardFailureBucket[]
  }
  setup: DashboardSetupStatus
  // 窗口内逐小时投递数量（已补齐无数据的小时）。
  trend?: DashboardTrendPoint[]
  // 登录失效或监听异常、需要用户处理的账号。
  account_issues?: DashboardAccountIssue[]
  ai?: {
    profiles: number
    runs: number
    success: number
    failed: number
    tokens: number
  }
}

export interface MessageDeliveryCounts {
  total: number
  pending: number
  processing: number
  success: number
  failed: number
  retrying: number
  dead: number
  cancelled: number
}

export interface MessageItem {
  content_revision?: number
  id: number
  source_id: number
  source_name: string
  source_type: string
  source_username?: string
  external_message_id: number
  grouped_id?: number
  message_type: string
  sender_peer_type?: string
  sender_id?: number
  sender_name?: string
  text?: string
  media: Array<Record<string, unknown>>
  links: Array<{ url: string; title?: string }>
  original_url?: string
  sent_at?: string
  received_at: string
  created_at: string
  deliveries: MessageDeliveryCounts
}

export interface MessageDeliveryRef {
  id: number
  sink_id: number
  sink_name: string
  sink_type: string
  origin_type: string
  origin_id?: number
  origin_node_id?: number
  flow_name?: string
  status: string
  attempt_count: number
  max_attempts: number
  last_error?: string
  created_at: string
  updated_at: string
}

export interface MessageDetail {
  decisions?: DecisionRecord[]
  message: MessageItem
  deliveries: MessageDeliveryRef[]
}

export interface ApiToken {
  id: number
  name: string
  revoked: boolean
  created_at: string
  last_used_at?: string
  revoked_at?: string
}

export interface TokenCreated {
  id: number
  name: string
  token: string
}

export interface LoginFlow {
  flow_id: string
  account_id: number
  method: string
  status: string
  current_step: string
  expires_at: string
  qr_url?: string
  qr_expires_at?: string
  last_error?: string
  completed_at?: string
}

export interface BootstrapStatus {
  auth_enabled: boolean
  can_bootstrap: boolean
}

// SetupStatus 是零配置启动的安装向导状态。
export interface SetupStatus {
  needs_setup: boolean
  // setup：等待填写数据库；starting：启动中；start_failed：启动失败自动重试；ready：正常运行。
  phase: 'setup' | 'starting' | 'start_failed' | 'ready'
  // env：环境变量指定；file：配置文件；none：未提供。
  database_source: 'env' | 'file' | 'none' | ''
  key_source: 'env' | 'file' | 'none' | ''
}

export interface Me {
  auth_enabled: boolean
  authenticated: boolean
  can_bootstrap: boolean
  username?: string
  credential_type?: string
}

export interface TelegramApp {
  id: number
  name: string
  app_id: number
  enabled: boolean
  has_hash: boolean
  created_at: string
  updated_at: string
}

export interface SharedProxy {
  id: number
  name: string
  type: string
  addr: string
  username?: string
  enabled: boolean
  has_password: boolean
  created_at: string
  updated_at: string
}

// --- 系统设置（对应 internal/api/dto/settings.go） ---

export interface MediaS3Settings {
  enabled: boolean
  endpoint: string
  region: string
  bucket: string
  access_key: string
  use_ssl: boolean
  key_prefix: string
  public_base_url: string
  auto_cleanup: boolean
}

export interface MediaDownloadSettings {
  image_max_mb: number
  file_max_mb: number
  // 文件扩展名白名单（不带点）；空列表表示不限类型。
  file_types: string[]
}

export interface MediaSettings {
  dir: string
  public_base_url: string
  url_ttl_hours: number
  retention_hours: number
  download: MediaDownloadSettings
  s3: MediaS3Settings
  has_s3_secret: boolean
  // database：页面已保存；file：仍在使用配置文件默认值。
  source: 'database' | 'file'
}

export interface MediaSettingsRequest {
  dir: string
  public_base_url: string
  url_ttl_hours: number
  retention_hours: number
  download: MediaDownloadSettings
  s3: MediaS3Settings
  // 省略表示保留已有 secret。
  s3_secret_key?: string
}

export interface MediaS3TestResult {
  success: boolean
  error?: string
}

export interface MediaCleanupRequest {
  delete_local: boolean
  delete_remote: boolean
}

export interface MediaCleanupResult {
  deleted_local_files: number
  deleted_remote_objects: number
  retention_hours: number
}

export interface DataRetentionSettings {
  decisions_retention_days: number
  messages_retention_days: number
  delivery_tasks_retention_days: number
  ai_runs_retention_days: number
  // database：页面已保存；file：使用内置默认值。
  source: 'database' | 'file'
}

export interface DataRetentionRequest {
  decisions_retention_days: number
  messages_retention_days: number
  delivery_tasks_retention_days: number
  ai_runs_retention_days: number
}

export type DataCleanupTarget = 'messages' | 'delivery_tasks' | 'ai_runs' | 'decisions'

export interface DataCleanupRequest {
  targets: DataCleanupTarget[]
}

export interface DataCleanupResult {
  deleted_decisions: number
  deleted_messages: number
  deleted_delivery_tasks: number
  deleted_ai_runs: number
  limit_reached: DataCleanupTarget[]
  retention: DataRetentionSettings
}

export type BackupCounts = Record<string, number>

export interface BackupManifest {
  version: number
  installation_id: string
  created_at: string
  includes_session: boolean
  counts: BackupCounts
}

export interface BackupPreview {
  manifest: BackupManifest
  target_empty: boolean
  same_installation: boolean
  can_restore: boolean
  warning?: string
}

export interface BackupRestoreResult {
  counts: BackupCounts
  restart_required: boolean
}

// --- AI 整理 ---

export interface AIProvider {
  id: string
  name: string
  provider_type: string
  api_type: 'chat_completions' | 'responses' | string
  base_url: string
  model: string
  timeout_seconds: number
  max_retries: number
  default_temperature: number
  supports_vision: boolean
  vision_model?: string
  enabled: boolean
  is_default: boolean
  has_api_key: boolean
}

export interface AIProviderRequest {
  name: string
  provider_type: string
  api_type: 'chat_completions' | 'responses' | string
  base_url: string
  model: string
  timeout_seconds: number
  max_retries: number
  default_temperature: number
  supports_vision: boolean
  vision_model?: string
  enabled?: boolean
  is_default?: boolean
  api_key?: string
}

export interface AIDigestSchedule {
  type: 'manual' | 'interval' | 'daily' | 'cron' | string
  interval_minutes?: number
  time?: string
  timezone?: string
  cron?: string
  next_run_at?: string
}

export interface AIDigestWindow {
  type: 'last_duration' | 'since_last_run' | string
  duration_minutes?: number
}

export interface AIDigestModelConfig {
  provider_id?: string
  model?: string
  temperature?: number
  max_tokens?: number
}

export interface AIDigestLimits {
  max_messages_per_run?: number
  max_chars_per_message?: number
  max_prompt_chars?: number
}

export interface AIDigestMultimodalConfig {
  enabled: boolean
  allow_external_media: boolean
  image_detail?: 'low' | 'high' | 'original' | 'auto' | string
  max_images_per_run?: number
  max_image_bytes?: number
  max_total_image_bytes?: number
  failure_mode?: string
}

export interface AIDigestMediaAudit {
  message_id: number
  media_index: number
  grouped_id?: number
  file_name?: string
  mime_type?: string
  size?: number
  sha256?: string
  status: 'included' | 'skipped' | 'failed' | string
  reason?: string
}

export interface AIDigestProfileStats {
  since_hours: number
  runs: number
  success: number
  failed: number
  tokens: number
}

export interface AIDigestProfile {
  id: number
  name: string
  enabled: boolean
  source_ids: number[]
  filter_id: number
  filter_ids: number[]
  conditions: ConditionConfig[]
  schedule: AIDigestSchedule
  window: AIDigestWindow
  dedupe: { enabled: boolean }
  prompt_template: string
  output_format: string
  output_template_id: number
  output_template: string
  target_sink_ids: number[]
  model_config: AIDigestModelConfig
  limits: AIDigestLimits
  multimodal: AIDigestMultimodalConfig
  recent_run?: AIDigestRun
  stats?: AIDigestProfileStats
  created_at: string
  updated_at: string
}

export interface AIDigestOutputTemplate {
  id: number
  name: string
  description: string
  format: string
  content: string
  built_in: boolean
  created_at: string
  updated_at: string
}

export type AIDigestOutputTemplateRequest = Pick<AIDigestOutputTemplate, 'name' | 'description' | 'format' | 'content'>

export type AIDigestProfileRequest = Omit<AIDigestProfile, 'id' | 'recent_run' | 'created_at' | 'updated_at'>

export interface AIDigestRun {
  id: number
  profile_id?: number
  status: string
  trigger_type: string
  window_start: string
  window_end: string
  input_message_count: number
  included_count: number
  excluded_count: number
  prompt_message_count: number
  prompt_omitted_count: number
  prompt_chars: number
  delivery_task_ids: number[]
  provider_id?: string
  provider_name?: string
  model_name?: string
  token_usage: {
    prompt_tokens?: number
    completion_tokens?: number
    total_tokens?: number
  }
  media_audit?: AIDigestMediaAudit[]
  error?: string
  error_readable?: string
  started_at?: string
  finished_at?: string
  created_at: string
  delivery_tasks?: Array<{
    id: number
    sink_id: number
    status: string
    attempt_count: number
    last_error?: string
    last_error_readable?: string
  }>
}

export interface AIDigestMessageRef {
  id: number
  source_id: number
  external_message_id?: number
  grouped_id?: number
  message_type: string
  sender_peer_type?: string
  sender_id?: number
  sender_name?: string
  text?: string
  original_url?: string
  sent_at?: string
  received_at: string
  created_at?: string
  media?: unknown[]
  links?: Array<{ url: string; title?: string }>
}

export interface AIDigestRunItem {
  filter_trace?: NodeDecision
  message_id: number
  source_id: number
  included: boolean
  reason?: string
  sort_order: number
  message?: AIDigestMessageRef
}

export interface AIDigestOutput {
  id: number
  run_id: number
  format: string
  title?: string
  content: string
  raw_response?: unknown
  created_at: string
}

export interface AIDigestRunDetail {
  run: AIDigestRun
  items: AIDigestRunItem[]
  output?: AIDigestOutput
  request?: {
    system_prompt: string
    user_prompt: string
    request_config: {
      provider_id?: string
      provider_name?: string
      api_type?: string
      model?: string
      temperature?: number
      max_tokens?: number
      multimodal?: {
        enabled: boolean
        image_detail: string
        max_images_per_run: number
        max_image_bytes: number
        max_total_image_bytes: number
        included: number
        skipped: number
        failed: number
      }
    }
  }
}

export interface AIProviderTestResult {
  success: boolean
  text?: string
  error?: string
}

export interface AIDigestPreset {
  id: string
  name: string
  description: string
  prompt_template: string
  output_format: string
  output_template: string
  schedule: AIDigestSchedule
  window: AIDigestWindow
  dedupe: { enabled: boolean }
  model_config: AIDigestModelConfig
  limits: AIDigestLimits
  multimodal: AIDigestMultimodalConfig
}

// --- 聊天归档 ---

export interface ChatArchive {
  id: number
  account_id: number
  peer_type: string
  peer_id: number
  peer_name?: string
  peer_username?: string
  min_message_id: number
  max_message_id: number
  message_count: number
  media_count: number
  last_synced_at?: string
  created_at: string
  updated_at: string
}

export interface ChatExportJob {
  id: number
  archive_id: number
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'cancelled'
  from_date?: string
  to_date?: string
  from_message_id?: number
  to_message_id?: number
  include_media: boolean
  media_max_bytes?: number
  max_messages?: number
  fetched_count: number
  media_count: number
  /** 非 0 表示本次未拉完，可从该消息 id 续传。 */
  resume_from?: number
  cancel_requested: boolean
  last_error?: string
  started_at?: string
  finished_at?: string
  created_at: string
  updated_at: string
}

export interface ChatArchiveMedia {
  type: string
  file_name?: string
  mime_type?: string
  size?: number
  width?: number
  height?: number
  duration?: number
  caption?: string
  storage_key?: string
  downloaded: boolean
}

export interface ChatArchiveMessage {
  id: number
  message_id: number
  grouped_id?: number
  reply_to_message_id?: number
  direction: 'in' | 'out'
  sender_id?: number
  sender_name?: string
  sender_username?: string
  message_type: string
  text?: string
  entities?: Array<{ type: string; offset: number; length: number; url?: string }>
  media: ChatArchiveMedia[]
  forward?: { from_id?: number; from_name?: string; date?: string; channel_post?: number }
  reactions?: Array<{ emoticon: string; count: number }>
  service_action?: string
  views?: number
  date?: string
  edit_date?: string
}

export interface ChatExportCreateRequest {
  account_id: number
  peer_type: string
  peer_id: number
  from_date?: string
  to_date?: string
  from_message_id?: number
  to_message_id?: number
  max_messages?: number
  include_media?: boolean
  media_max_bytes?: number
}

export interface ChatExportCreated {
  data: ChatExportJob
  archive: ChatArchive
}
