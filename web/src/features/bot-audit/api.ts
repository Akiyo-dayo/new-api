/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/
import { api } from '@/lib/api'

import type {
  BotAuditLogItem,
  BotBindingAdminItem,
  BotClientInput,
  BotClientItem,
  BotOpsOverview,
  BotOpsSettings,
  BotRevertPreview,
  UserBotBindTokenData,
  UserBotBindingStatus,
} from './types'

interface ApiEnvelope<T> {
  success: boolean
  message?: string
  data: T
}

export async function getBotOpsOverview() {
  const res = await api.get<
    ApiEnvelope<{ overview: BotOpsOverview; quota_per_unit: number }>
  >('/api/admin/bot-ops/overview')
  return res.data
}

export async function listBotAuditLogs(params: {
  page?: number
  page_size?: number
  bot_id?: string
  action?: string
  status?: string
  keyword?: string
}) {
  const res = await api.get<
    ApiEnvelope<{
      items: BotAuditLogItem[]
      total: number
      page: number
      page_size: number
      quota_per_unit: number
    }>
  >('/api/admin/bot-ops/audit-logs', { params })
  return res.data
}

export async function previewBotRevert(opId: string) {
  const res = await api.get<ApiEnvelope<BotRevertPreview>>(
    `/api/admin/bot-ops/audit-logs/${encodeURIComponent(opId)}/revert-preview`
  )
  return res.data
}

export async function revertBotAuditLog(
  opId: string,
  payload: {
    reason: string
    refund_daily_drop: boolean
    reset_checkin: boolean
  }
) {
  const res = await api.post<ApiEnvelope<BotAuditLogItem>>(
    `/api/admin/bot-ops/audit-logs/${encodeURIComponent(opId)}/revert`,
    payload
  )
  return res.data
}

export async function listBotClients() {
  const res = await api.get<ApiEnvelope<BotClientItem[]>>(
    '/api/admin/bot-ops/clients'
  )
  return res.data
}

export async function createBotClient(payload: BotClientInput) {
  const res = await api.post<
    ApiEnvelope<{ client: BotClientItem; secret: string }>
  >('/api/admin/bot-ops/clients', payload)
  return res.data
}

export async function updateBotClient(id: number, payload: BotClientInput) {
  const res = await api.put<ApiEnvelope<BotClientItem>>(
    `/api/admin/bot-ops/clients/${id}`,
    payload
  )
  return res.data
}

export async function rotateBotClientSecret(id: number) {
  const res = await api.post<
    ApiEnvelope<{ client: BotClientItem; secret: string }>
  >(`/api/admin/bot-ops/clients/${id}/rotate-secret`)
  return res.data
}

export async function deleteBotClient(id: number) {
  const res = await api.delete<ApiEnvelope<unknown>>(
    `/api/admin/bot-ops/clients/${id}`
  )
  return res.data
}

export async function listBotBindings(params: {
  page?: number
  page_size?: number
  protocol?: string
  status?: string
  keyword?: string
}) {
  const res = await api.get<
    ApiEnvelope<{
      items: BotBindingAdminItem[]
      total: number
      page: number
      page_size: number
    }>
  >('/api/admin/bot-ops/bindings', { params })
  return res.data
}

export async function forceUnbindBotBinding(id: number) {
  const res = await api.delete<ApiEnvelope<unknown>>(
    `/api/admin/bot-ops/bindings/${id}`
  )
  return res.data
}

export async function getBotOpsSettings() {
  const res = await api.get<
    ApiEnvelope<{ settings: BotOpsSettings; quota_per_unit: number }>
  >('/api/admin/bot-ops/settings')
  return res.data
}

export async function updateBotOpsSettings(settings: BotOpsSettings) {
  const res = await api.put<ApiEnvelope<BotOpsSettings>>(
    '/api/admin/bot-ops/settings',
    settings
  )
  return res.data
}

// Logged-in user self-service APIs
export async function getUserBotBindingStatus() {
  const res = await api.get<ApiEnvelope<UserBotBindingStatus>>(
    '/api/user/bot-binding/status'
  )
  return res.data
}

export async function createUserBotBindToken() {
  const res = await api.post<ApiEnvelope<UserBotBindTokenData>>(
    '/api/user/bot-binding/token'
  )
  return res.data
}

export async function unbindUserBotProtocol(protocol: 'qq' | 'qbob') {
  const res = await api.delete<ApiEnvelope<unknown>>(
    `/api/user/bot-binding/${protocol}`
  )
  return res.data
}
