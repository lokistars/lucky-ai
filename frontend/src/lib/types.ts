export interface ProviderRec {
  id: number;
  name: string;
  type: string;
  enabled: boolean;
  base_url: string;
  api_key: string;
  auth_header: string;
  models: string[];
  default_model: string;
  has_api_key: boolean;
  created_at: string;
  updated_at: string;
}

export interface UsageByProvider {
  provider: string;
  requests: number;
  failures: number;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost_nano: number;
}

export interface UsageByModel {
  model: string;
  total_tokens: number;
  requests: number;
}

export interface UsageByModelTotal {
  provider: string;
  model: string;
  requests: number;
  failures: number;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost_nano: number;
  unpriced_requests: number;
}

export interface UsageByDay {
  day: string;
  total_tokens: number;
  requests: number;
  models: UsageByModel[];
}

export interface UsageByHour {
  hour: number;
  total_tokens: number;
  requests: number;
  models: UsageByModel[];
}

export interface UsageSummary {
  requests: number;
  failures: number;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  input_cost_nano: number;
  output_cost_nano: number;
  cache_read_cost_nano: number;
  cache_write_cost_nano: number;
  cost_nano: number;
  unpriced_requests: number;
  avg_latency_ms: number;
  avg_ttfb_ms: number;
  per_provider: UsageByProvider[];
  per_model: UsageByModelTotal[];
  per_day: UsageByDay[];
  per_hour: UsageByHour[];
}

export interface UsageEventRow {
  id: number;
  ts: number;
  provider: string;
  model: string;
  upstream_model: string;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  input_cost_nano: number;
  output_cost_nano: number;
  cache_read_cost_nano: number;
  cache_write_cost_nano: number;
  total_cost_nano: number;
  priced: boolean;
  stream: boolean;
  route: string;
  status: number;
  latency_ms: number;
  ttfb_ms: number;
  trace_id: string;
  host: string;
  key_id: number;
  key_name: string;
}

export interface GatewaySettings {
  usage_retention_days: number;
}

export interface APIKeyRec {
  id: number;
  name: string;
  key: string;
  enabled: boolean;
  models: string[];
  created_at: string;
  updated_at: string;
}

export interface ModelPriceRec {
  provider: string;
  model: string;
  input_price: string;
  output_price: string;
  cache_read_price: string;
  cache_write_price: string;
}

export interface AliasRec {
  id: number;
  alias: string;
  provider: string;
  model: string;
  enabled: boolean;
  resolved: boolean;
  created_at: string;
  updated_at: string;
}

export interface UsageEventsPage {
  events: UsageEventRow[];
  total: number;
  offset: number;
  limit: number;
}
