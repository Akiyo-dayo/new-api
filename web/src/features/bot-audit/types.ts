/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/

export interface BotOpsOverview {
  today_date: string
  today_recharge_quota: number
  today_recharge_amount: number
  today_deduct_quota: number
  today_deduct_amount: number
  today_transfer_quota: number
  today_transfer_amount: number
  today_checkin_quota: number
  today_checkin_amount: number
  today_checkin_count: number
  today_drop_used_quota: number
  today_drop_used_amount: number
  today_drop_cap_quota: number
  today_drop_cap_amount: number
  today_drop_remaining_quota: number
  today_drop_remaining_amount: number
  total_applied_count: number
  total_reverted_count: number
  active_bindings_count: number
  enabled_bot_clients_count: number
}

export interface BotAuditLogItem {
  id: number
  op_id: string
  idempotency_key: string
  bot_id: string
  protocol: string
  chat_scene: string
  action:
    | 'admin_recharge'
    | 'admin_deduct'
    | 'admin_transfer'
    | 'admin_bind'
    | 'group_checkin'
    | 'random_drop'
  operator_identity: string
  target_user_id: number
  target_username: string
  peer_user_id: number
  peer_username: string
  delta_quota: number
  delta_amount: number
  target_before_quota: number
  target_before_amount: number
  target_after_quota: number
  target_after_amount: number
  peer_before_quota: number
  peer_before_amount: number
  peer_after_quota: number
  peer_after_amount: number
  reason: string
  meta_json: string
  status: 'applied' | 'reverted'
  reverted_at: number
  reverted_by_admin_id: number
  reverted_by_username: string
  revert_reason: string
  revert_target_after_quota: number
  revert_peer_after_quota: number
  created_at: number
}

export interface BotRevertPreview {
  op_id: string
  action: string
  status: string
  can_revert: boolean
  delta_quota: number
  delta_amount: number
  target_user_id: number
  target_username: string
  target_current_quota: number
  target_current_amount: number
  target_projected_quota: number
  target_projected_amount: number
  target_will_be_negative: boolean
  peer_user_id?: number
  peer_username?: string
  peer_current_quota?: number
  peer_current_amount?: number
  peer_projected_quota?: number
  peer_projected_amount?: number
  peer_will_be_negative: boolean
  is_same_day_random_drop: boolean
  is_group_checkin: boolean
  is_admin_bind?: boolean
  binding_protocol?: string
  masked_platform_id?: string
}

export interface BotClientItem {
  id: number
  bot_id: string
  name: string
  enabled: boolean
  scopes: string[]
  allowed_admin_identities: string[]
  allowed_ips: string[]
  daily_drop_quota_limit: number
  remark: string
  created_at: number
  updated_at: number
  last_seen_at: number
  secret_configured: boolean
}

export interface BotClientInput {
  bot_id: string
  name: string
  enabled?: boolean
  scopes: string[]
  allowed_admin_identities: string[]
  allowed_ips?: string[]
  daily_drop_quota_limit: number
  remark?: string
}

export interface BotBindingAdminItem {
  id: number
  user_id: number
  protocol: 'qq' | 'qbob'
  platform_user_id: string
  status: 'active' | 'unbound'
  bound_at: number
  unbound_at: number
  rebind_cooldown_until: number
  bound_by_bot_id: string
  username: string
  display_name: string
  masked_email: string
}

export interface BotOpsSettings {
  enabled: boolean
  max_single_admin_quota: number
  global_daily_drop_quota: number
  drop_min_quota: number
  drop_max_quota: number
  drop_user_daily_max_count: number
  drop_user_cooldown_sec: number
  drop_group_cooldown_sec: number
  group_checkin_follow_site: boolean
  group_checkin_min_quota: number
  group_checkin_max_quota: number
  rebind_cooldown_days: number
  bind_token_ttl_seconds: number
}

export interface UserBotBindingSlot {
  protocol: 'qq' | 'qbob'
  bound: boolean
  binding_id?: number
  masked_platform_id?: string
  platform_user_id?: string
  bound_at?: number
  rebind_cooldown_until?: number
}

export interface UserBotBindingStatus {
  enabled: boolean
  has_email: boolean
  masked_email: string
  rebind_cooldown_days: number
  token_ttl_seconds: number
  slots: UserBotBindingSlot[]
}

export interface UserBotBindTokenData {
  token: string
  masked_email: string
  expires_at: number
  ttl_seconds: number
}
