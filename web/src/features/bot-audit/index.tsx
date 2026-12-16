/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/
import {
  AlertTriangle,
  Bot,
  Copy,
  KeyRound,
  Link2,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  ShieldAlert,
  SlidersHorizontal,
  Trash2,
  Unlink,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Progress } from '@/components/ui/progress'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'

import {
  createBotClient,
  deleteBotClient,
  forceUnbindBotBinding,
  getBotOpsOverview,
  getBotOpsSettings,
  listBotAuditLogs,
  listBotBindings,
  listBotClients,
  previewBotRevert,
  revertBotAuditLog,
  rotateBotClientSecret,
  updateBotClient,
  updateBotOpsSettings,
} from './api'
import type {
  BotAuditLogItem,
  BotBindingAdminItem,
  BotClientItem,
  BotOpsOverview,
  BotOpsSettings,
  BotRevertPreview,
} from './types'

const ACTION_LABELS: Record<
  BotAuditLogItem['action'],
  { label: string; className: string }
> = {
  admin_recharge: {
    label: '管理员充值',
    className: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
  },
  admin_deduct: {
    label: '管理员扣款',
    className: 'bg-rose-500/15 text-rose-700 dark:text-rose-300',
  },
  admin_transfer: {
    label: '余额互转',
    className: 'bg-sky-500/15 text-sky-700 dark:text-sky-300',
  },
  admin_bind: {
    label: '管理员代绑',
    className: 'bg-violet-500/15 text-violet-700 dark:text-violet-300',
  },
  group_checkin: {
    label: '群聊签到',
    className: 'bg-indigo-500/15 text-indigo-700 dark:text-indigo-300',
  },
  random_drop: {
    label: '随机掉落',
    className: 'bg-amber-500/15 text-amber-700 dark:text-amber-300',
  },
}

const ALL_SCOPES = [
  { id: 'admin_quota', label: '管理员资金四件套' },
  { id: 'group_checkin', label: '群聊签到与绑定' },
  { id: 'random_drop', label: '群聊随机掉落' },
]

function formatTs(ts: number): string {
  if (!ts) return '-'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}

function fmtAmount(v: number): string {
  return `¥${v.toFixed(2)}`
}

export function BotAuditConsole() {
  const [activeTab, setActiveTab] = useState('audit')
  const [quotaPerUnit, setQuotaPerUnit] = useState(500000)

  // Overview
  const [overview, setOverview] = useState<BotOpsOverview | null>(null)

  // Audit logs
  const [logs, setLogs] = useState<BotAuditLogItem[]>([])
  const [logsTotal, setLogsTotal] = useState(0)
  const [logsPage, setLogsPage] = useState(1)
  const [logActionFilter, setLogActionFilter] = useState('')
  const [logStatusFilter, setLogStatusFilter] = useState('')
  const [logKeyword, setLogKeyword] = useState('')
  const [logsLoading, setLogsLoading] = useState(false)

  // Revert modal
  const [revertOpen, setRevertOpen] = useState(false)
  const [revertPreview, setRevertPreview] = useState<BotRevertPreview | null>(
    null
  )
  const [revertReason, setRevertReason] = useState('')
  const [refundDailyDrop, setRefundDailyDrop] = useState(true)
  const [resetCheckin, setResetCheckin] = useState(false)
  const [reverting, setReverting] = useState(false)

  // Clients
  const [clients, setClients] = useState<BotClientItem[]>([])
  const [clientDialogOpen, setClientDialogOpen] = useState(false)
  const [editingClient, setEditingClient] = useState<BotClientItem | null>(null)
  const [clientBotId, setClientBotId] = useState('')
  const [clientName, setClientName] = useState('')
  const [clientEnabled, setClientEnabled] = useState(true)
  const [clientScopes, setClientScopes] = useState<string[]>([
    'admin_quota',
    'group_checkin',
    'random_drop',
  ])
  const [clientAdminIdsText, setClientAdminIdsText] = useState('')
  const [clientIPsText, setClientIPsText] = useState('')
  const [clientDailyDropAmount, setClientDailyDropAmount] = useState('0')
  const [clientRemark, setClientRemark] = useState('')
  const [revealedSecret, setRevealedSecret] = useState<{
    botId: string
    secret: string
  } | null>(null)

  // Settings
  const [settings, setSettings] = useState<BotOpsSettings | null>(null)
  const [amountDrafts, setAmountDrafts] = useState({
    maxSingleAdmin: '10000',
    globalDailyDrop: '100',
    dropMin: '0.10',
    dropMax: '2.00',
    groupCheckinMin: '0.10',
    groupCheckinMax: '1.00',
  })
  const [savingSettings, setSavingSettings] = useState(false)

  // Bindings
  const [bindings, setBindings] = useState<BotBindingAdminItem[]>([])
  const [bindingsTotal, setBindingsTotal] = useState(0)
  const [bindingKeyword, setBindingKeyword] = useState('')
  const [bindingProtocol, setBindingProtocol] = useState('')

  const loadOverview = useCallback(async () => {
    try {
      const res = await getBotOpsOverview()
      if (res.success && res.data) {
        setOverview(res.data.overview)
        if (res.data.quota_per_unit > 0) {
          setQuotaPerUnit(res.data.quota_per_unit)
        }
      }
    } catch {
      toast.error('加载智械审计台概览失败')
    }
  }, [])

  const loadLogs = useCallback(async () => {
    setLogsLoading(true)
    try {
      const res = await listBotAuditLogs({
        page: logsPage,
        page_size: 20,
        action: logActionFilter || undefined,
        status: logStatusFilter || undefined,
        keyword: logKeyword.trim() || undefined,
      })
      if (res.success && res.data) {
        setLogs(res.data.items ?? [])
        setLogsTotal(res.data.total ?? 0)
      }
    } catch {
      toast.error('加载审计流水失败')
    } finally {
      setLogsLoading(false)
    }
  }, [logsPage, logActionFilter, logStatusFilter, logKeyword])

  const loadClients = useCallback(async () => {
    try {
      const res = await listBotClients()
      if (res.success) {
        setClients(res.data ?? [])
      }
    } catch {
      toast.error('加载 Bot 客户端列表失败')
    }
  }, [])

  const loadSettings = useCallback(async () => {
    try {
      const res = await getBotOpsSettings()
      if (res.success && res.data) {
        const s = res.data.settings
        const qpu =
          res.data.quota_per_unit > 0 ? res.data.quota_per_unit : quotaPerUnit
        setSettings(s)
        if (res.data.quota_per_unit > 0) {
          setQuotaPerUnit(res.data.quota_per_unit)
        }
        const fmtDraft = (q: number) => {
          const val = q / qpu
          return Number.isInteger(val) ? String(val) : val.toFixed(2)
        }
        setAmountDrafts({
          maxSingleAdmin: fmtDraft(s.max_single_admin_quota),
          globalDailyDrop: fmtDraft(s.global_daily_drop_quota),
          dropMin: fmtDraft(s.drop_min_quota),
          dropMax: fmtDraft(s.drop_max_quota),
          groupCheckinMin: fmtDraft(s.group_checkin_min_quota),
          groupCheckinMax: fmtDraft(s.group_checkin_max_quota),
        })
      }
    } catch {
      toast.error('加载配额与策略配置失败')
    }
  }, [quotaPerUnit])

  const loadBindings = useCallback(async () => {
    try {
      const res = await listBotBindings({
        page: 1,
        page_size: 50,
        protocol: bindingProtocol || undefined,
        keyword: bindingKeyword.trim() || undefined,
      })
      if (res.success && res.data) {
        setBindings(res.data.items ?? [])
        setBindingsTotal(res.data.total ?? 0)
      }
    } catch {
      toast.error('加载账号绑定列表失败')
    }
  }, [bindingProtocol, bindingKeyword])

  useEffect(() => {
    void loadOverview()
    void loadLogs()
  }, [loadOverview, loadLogs])

  useEffect(() => {
    if (activeTab === 'clients') void loadClients()
    if (activeTab === 'settings') void loadSettings()
    if (activeTab === 'bindings') void loadBindings()
  }, [activeTab, loadClients, loadSettings, loadBindings])

  const handleOpenRevert = async (item: BotAuditLogItem) => {
    try {
      const res = await previewBotRevert(item.op_id)
      if (!res.success || !res.data) {
        toast.error(res.message || '无法预览撤销影响')
        return
      }
      setRevertPreview(res.data)
      setRevertReason('')
      setRefundDailyDrop(res.data.is_same_day_random_drop)
      setResetCheckin(false)
      setRevertOpen(true)
    } catch {
      toast.error('获取撤销预览失败')
    }
  }

  const handleConfirmRevert = async () => {
    if (!revertPreview) return
    setReverting(true)
    try {
      const res = await revertBotAuditLog(revertPreview.op_id, {
        reason: revertReason.trim() || '管理员后台强制冲正撤销',
        refund_daily_drop: refundDailyDrop,
        reset_checkin: resetCheckin,
      })
      if (!res.success) {
        toast.error(res.message || '撤销失败')
        return
      }
      toast.success(`操作 ${revertPreview.op_id} 已强制冲正撤销`)
      setRevertOpen(false)
      setRevertPreview(null)
      void loadOverview()
      void loadLogs()
    } catch {
      toast.error('执行撤销失败')
    } finally {
      setReverting(false)
    }
  }

  const openCreateClient = () => {
    setEditingClient(null)
    setClientBotId('')
    setClientName('')
    setClientEnabled(true)
    setClientScopes(['admin_quota', 'group_checkin', 'random_drop'])
    setClientAdminIdsText('')
    setClientIPsText('')
    setClientDailyDropAmount('0')
    setClientRemark('')
    setClientDialogOpen(true)
  }

  const openEditClient = (c: BotClientItem) => {
    setEditingClient(c)
    setClientBotId(c.bot_id)
    setClientName(c.name)
    setClientEnabled(c.enabled)
    setClientScopes(c.scopes ?? [])
    setClientAdminIdsText((c.allowed_admin_identities ?? []).join('\n'))
    setClientIPsText((c.allowed_ips ?? []).join('\n'))
    setClientDailyDropAmount(
      c.daily_drop_quota_limit > 0
        ? (c.daily_drop_quota_limit / quotaPerUnit).toFixed(2)
        : '0'
    )
    setClientRemark(c.remark ?? '')
    setClientDialogOpen(true)
  }

  const handleSaveClient = async () => {
    const adminIds = clientAdminIdsText
      .split(/[\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    const ips = clientIPsText
      .split(/[\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    const dropAmt = Number.parseFloat(clientDailyDropAmount || '0')
    const dropQuota =
      Number.isFinite(dropAmt) && dropAmt > 0
        ? Math.round(dropAmt * quotaPerUnit)
        : 0

    try {
      if (editingClient) {
        const res = await updateBotClient(editingClient.id, {
          bot_id: editingClient.bot_id,
          name: clientName.trim(),
          enabled: clientEnabled,
          scopes: clientScopes,
          allowed_admin_identities: adminIds,
          allowed_ips: ips,
          daily_drop_quota_limit: dropQuota,
          remark: clientRemark.trim(),
        })
        if (!res.success) {
          toast.error(res.message || '更新失败')
          return
        }
        toast.success('Bot 客户端已更新')
      } else {
        const res = await createBotClient({
          bot_id: clientBotId.trim(),
          name: clientName.trim(),
          enabled: clientEnabled,
          scopes: clientScopes,
          allowed_admin_identities: adminIds,
          allowed_ips: ips,
          daily_drop_quota_limit: dropQuota,
          remark: clientRemark.trim(),
        })
        if (!res.success || !res.data) {
          toast.error(res.message || '创建失败')
          return
        }
        toast.success('Bot 客户端创建成功，请妥善保存一次性密钥')
        setRevealedSecret({
          botId: res.data.client.bot_id,
          secret: res.data.secret,
        })
      }
      setClientDialogOpen(false)
      void loadClients()
      void loadOverview()
    } catch {
      toast.error('保存 Bot 客户端失败')
    }
  }

  const handleRotateSecret = async (c: BotClientItem) => {
    try {
      const res = await rotateBotClientSecret(c.id)
      if (!res.success || !res.data) {
        toast.error(res.message || '轮换密钥失败')
        return
      }
      setRevealedSecret({
        botId: c.bot_id,
        secret: res.data.secret,
      })
      toast.success(`已为 ${c.bot_id} 签发新密钥，旧密钥立即失效`)
    } catch {
      toast.error('轮换密钥失败')
    }
  }

  const handleDeleteClient = async (c: BotClientItem) => {
    try {
      const res = await deleteBotClient(c.id)
      if (!res.success) {
        toast.error(res.message || '删除失败')
        return
      }
      toast.success(`已删除 Bot 客户端 ${c.bot_id}`)
      void loadClients()
      void loadOverview()
    } catch {
      toast.error('删除 Bot 客户端失败')
    }
  }

  const handleSaveSettings = async () => {
    if (!settings) return
    const parseAmountToQuota = (raw: string, label: string, allowZero = false) => {
      const n = Number.parseFloat((raw || '').trim())
      if (!Number.isFinite(n) || n < 0 || (!allowZero && n <= 0)) {
        toast.error(`${label}必须是${allowZero ? '大于等于 0' : '大于 0'}的数字`)
        return null
      }
      return Math.round(n * quotaPerUnit)
    }
    const maxSingle = parseAmountToQuota(amountDrafts.maxSingleAdmin, '单笔管理员操作硬上限')
    const globalDaily = parseAmountToQuota(amountDrafts.globalDailyDrop, '全站每日随机掉落总上限', true)
    const dropMin = parseAmountToQuota(amountDrafts.dropMin, '单次随机掉落最小额')
    const dropMax = parseAmountToQuota(amountDrafts.dropMax, '单次随机掉落最大额')
    const chkMin = parseAmountToQuota(amountDrafts.groupCheckinMin, '群签到最小奖励', true)
    const chkMax = parseAmountToQuota(amountDrafts.groupCheckinMax, '群签到最大奖励', true)
    if (
      maxSingle === null ||
      globalDaily === null ||
      dropMin === null ||
      dropMax === null ||
      chkMin === null ||
      chkMax === null
    ) {
      return
    }
    if (dropMax < dropMin) {
      toast.error('单次随机掉落最大额不能小于最小额')
      return
    }
    if (chkMax < chkMin) {
      toast.error('群签到最大奖励不能小于最小奖励')
      return
    }
    const payload: BotOpsSettings = {
      ...settings,
      max_single_admin_quota: maxSingle,
      global_daily_drop_quota: globalDaily,
      drop_min_quota: dropMin,
      drop_max_quota: dropMax,
      group_checkin_min_quota: chkMin,
      group_checkin_max_quota: chkMax,
    }
    setSavingSettings(true)
    try {
      const res = await updateBotOpsSettings(payload)
      if (!res.success) {
        toast.error(res.message || '保存配置失败')
        return
      }
      setSettings(payload)
      toast.success('智械审计台全局策略已保存生效')
      void loadOverview()
    } catch {
      toast.error('保存策略失败')
    } finally {
      setSavingSettings(false)
    }
  }

  const handleForceUnbind = async (b: BotBindingAdminItem) => {
    try {
      const res = await forceUnbindBotBinding(b.id)
      if (!res.success) {
        toast.error(res.message || '强解失败')
        return
      }
      toast.success(`已强制解除 UID #${b.user_id} 的 ${b.protocol} 绑定（已清除冷却）`)
      void loadBindings()
      void loadOverview()
    } catch {
      toast.error('强制解绑失败')
    }
  }

  const dropPercent =
    overview && overview.today_drop_cap_quota > 0
      ? Math.min(
          100,
          Math.round(
            (overview.today_drop_used_quota / overview.today_drop_cap_quota) *
              100
          )
        )
      : 0

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        <span className='inline-flex min-w-0 items-center gap-2'>
          <Bot className='size-5 shrink-0 text-primary' />
          <span className='truncate'>智械审计台</span>
          <Badge variant='outline' className='shrink-0'>
            Bot Audit Console
          </Badge>
        </span>
      </SectionPageLayout.Title>

      <SectionPageLayout.Content>
        <div className='space-y-5'>
          {/* KPI Summary Strip */}
          <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            <Card>
              <CardHeader className='pb-2'>
                <CardDescription>今日 Bot 充值 / 扣款</CardDescription>
                <CardTitle className='flex flex-wrap items-baseline gap-1.5 text-xl tabular-nums'>
                  <span className='text-emerald-600 dark:text-emerald-400'>
                    {overview
                      ? `+${fmtAmount(overview.today_recharge_amount)}`
                      : '--'}
                  </span>
                  <span className='text-sm font-normal text-muted-foreground'>
                    /
                  </span>
                  <span className='text-rose-600 dark:text-rose-400'>
                    {overview
                      ? `-${fmtAmount(overview.today_deduct_amount)}`
                      : '--'}
                  </span>
                </CardTitle>
              </CardHeader>
              <CardContent className='text-xs text-muted-foreground'>
                今日净变动：
                {overview
                  ? `${overview.today_recharge_amount - overview.today_deduct_amount >= 0 ? '+' : '-'}${fmtAmount(Math.abs(overview.today_recharge_amount - overview.today_deduct_amount))}`
                  : '--'}{' '}
                · 历史已撤销：{overview?.total_reverted_count ?? 0} 笔
              </CardContent>
            </Card>

            <Card>
              <CardHeader className='pb-2'>
                <CardDescription>今日 Bot 余额互转</CardDescription>
                <CardTitle className='text-2xl tabular-nums'>
                  {overview ? fmtAmount(overview.today_transfer_amount) : '--'}
                </CardTitle>
              </CardHeader>
              <CardContent className='text-xs text-muted-foreground'>
                在线启用 Bot：{overview?.enabled_bot_clients_count ?? 0} 个 · 有效流水 {overview?.total_applied_count ?? 0} 笔
              </CardContent>
            </Card>

            <Card>
              <CardHeader className='pb-2'>
                <CardDescription>
                  今日随机掉落池 ({overview?.today_date ?? '--'})
                </CardDescription>
                <CardTitle className='text-2xl tabular-nums'>
                  {overview
                    ? `${fmtAmount(overview.today_drop_used_amount)} / ${fmtAmount(overview.today_drop_cap_amount)}`
                    : '--'}
                </CardTitle>
              </CardHeader>
              <CardContent className='space-y-1.5'>
                <Progress value={dropPercent} className='h-2' />
                <div className='text-xs text-muted-foreground'>
                  剩余可发：{overview ? fmtAmount(overview.today_drop_remaining_amount) : '--'} ({dropPercent}%)
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className='pb-2'>
                <CardDescription>今日群聊签到与绑定</CardDescription>
                <CardTitle className='text-2xl tabular-nums'>
                  {overview ? fmtAmount(overview.today_checkin_amount) : '--'}
                </CardTitle>
              </CardHeader>
              <CardContent className='text-xs text-muted-foreground'>
                今日群签到：{overview?.today_checkin_count ?? 0} 人次 · 活跃账号绑定：{overview?.active_bindings_count ?? 0}
              </CardContent>
            </Card>
          </div>

          <Tabs value={activeTab} onValueChange={setActiveTab}>
            <TabsList>
              <TabsTrigger value='audit'>审计流水与回滚</TabsTrigger>
              <TabsTrigger value='clients'>Bot 客户端管理</TabsTrigger>
              <TabsTrigger value='settings'>配额与规则策略</TabsTrigger>
              <TabsTrigger value='bindings'>账号绑定管理</TabsTrigger>
            </TabsList>

            {/* Tab 1: Audit Logs & Rollback */}
            <TabsContent value='audit' className='space-y-4'>
              <Card>
                <CardHeader className='flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'>
                  <div>
                    <CardTitle>Bot 资金操作审计账本</CardTitle>
                    <CardDescription>
                      监测所有经 Bot 执行的充值、扣款、余额互转、群签到与随机掉落，支持一键撤销并原额退回/扣回（余额不足时允许扣成负余额）
                    </CardDescription>
                  </div>
                  <Button
                    variant='outline'
                    size='sm'
                    onClick={() => {
                      void loadOverview()
                      void loadLogs()
                    }}
                  >
                    <RefreshCw className='mr-1.5 size-4' />
                    刷新
                  </Button>
                </CardHeader>
                <CardContent className='space-y-4'>
                  <div className='flex flex-wrap gap-2'>
                    <Input
                      placeholder='搜索单号 / 用户名 / 操作人 / 备注...'
                      value={logKeyword}
                      onChange={(e) => {
                        setLogKeyword(e.target.value)
                        setLogsPage(1)
                      }}
                      className='w-64'
                    />
                    <select
                      className='h-9 rounded-md border border-input bg-background px-3 text-sm'
                      value={logActionFilter}
                      onChange={(e) => {
                        setLogActionFilter(e.target.value)
                        setLogsPage(1)
                      }}
                    >
                      <option value=''>全部类型</option>
                      <option value='admin_recharge'>管理员充值</option>
                      <option value='admin_deduct'>管理员扣款</option>
                      <option value='admin_transfer'>余额互转</option>
                      <option value='admin_bind'>管理员代绑</option>
                      <option value='group_checkin'>群聊签到</option>
                      <option value='random_drop'>随机掉落</option>
                    </select>
                    <select
                      className='h-9 rounded-md border border-input bg-background px-3 text-sm'
                      value={logStatusFilter}
                      onChange={(e) => {
                        setLogStatusFilter(e.target.value)
                        setLogsPage(1)
                      }}
                    >
                      <option value=''>全部状态</option>
                      <option value='applied'>已入账</option>
                      <option value='reverted'>已撤销</option>
                    </select>
                  </div>

                  <div className='rounded-md border'>
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>单号 / 时间</TableHead>
                          <TableHead>类型 / 来源</TableHead>
                          <TableHead>目标用户</TableHead>
                          <TableHead>变动金额与快照</TableHead>
                          <TableHead>备注</TableHead>
                          <TableHead>状态</TableHead>
                          <TableHead className='text-right'>操作</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {logsLoading && (
                          <TableRow>
                            <TableCell
                              colSpan={7}
                              className='py-8 text-center text-muted-foreground'
                            >
                              加载中...
                            </TableCell>
                          </TableRow>
                        )}
                        {!logsLoading && logs.length === 0 && (
                          <TableRow>
                            <TableCell
                              colSpan={7}
                              className='py-8 text-center text-muted-foreground'
                            >
                              暂无 Bot 资金审计记录
                            </TableCell>
                          </TableRow>
                        )}
                        {!logsLoading &&
                          logs.map((item) => {
                            const meta = ACTION_LABELS[item.action] ?? {
                              label: item.action,
                              className: '',
                            }
                            return (
                              <TableRow key={item.id}>
                                <TableCell className='font-mono text-xs'>
                                  <div className='font-medium'>{item.op_id}</div>
                                  <div className='text-muted-foreground'>
                                    {formatTs(item.created_at)}
                                  </div>
                                </TableCell>
                                <TableCell className='text-xs'>
                                  <Badge
                                    variant='secondary'
                                    className={meta.className}
                                  >
                                    {meta.label}
                                  </Badge>
                                  <div className='mt-1 text-muted-foreground'>
                                    {item.bot_id} · {item.protocol}
                                  </div>
                                  <div className='font-mono text-[11px] text-muted-foreground'>
                                    {item.operator_identity}
                                  </div>
                                </TableCell>
                                <TableCell className='text-xs'>
                                  <div className='font-medium'>
                                    UID #{item.target_user_id} ·{' '}
                                    {item.target_username}
                                  </div>
                                  {item.action === 'admin_transfer' &&
                                    item.peer_user_id > 0 && (
                                      <div className='text-sky-600 dark:text-sky-400'>
                                        → UID #{item.peer_user_id} ·{' '}
                                        {item.peer_username}
                                      </div>
                                    )}
                                </TableCell>
                                <TableCell className='text-xs tabular-nums'>
                                  {item.action === 'admin_bind' ? (
                                    (() => {
                                      let bindMeta: {
                                        binding_protocol?: string
                                        masked_platform_id?: string
                                        force_replace?: boolean
                                      } = {}
                                      try {
                                        bindMeta = JSON.parse(
                                          item.meta_json || '{}'
                                        )
                                      } catch {
                                        bindMeta = {}
                                      }
                                      return (
                                        <>
                                          <div className='font-semibold text-violet-600 dark:text-violet-400'>
                                            绑定{' '}
                                            {(
                                              bindMeta.binding_protocol ||
                                              item.protocol
                                            ).toUpperCase()}
                                            :{bindMeta.masked_platform_id || '-'}
                                          </div>
                                          <div className='text-muted-foreground'>
                                            {bindMeta.force_replace
                                              ? '强制覆盖旧绑定'
                                              : '无余额变动'}
                                          </div>
                                        </>
                                      )
                                    })()
                                  ) : (
                                    <>
                                      <div className='font-semibold'>
                                        {item.action === 'admin_transfer'
                                          ? `互转 ${fmtAmount(item.delta_amount)}`
                                          : `${item.delta_amount >= 0 ? '+' : ''}${fmtAmount(item.delta_amount)}`}
                                      </div>
                                      <div className='text-muted-foreground'>
                                        {fmtAmount(item.target_before_amount)} →{' '}
                                        {fmtAmount(item.target_after_amount)}
                                      </div>
                                    </>
                                  )}
                                </TableCell>
                                <TableCell className='max-w-[180px] truncate text-xs'>
                                  {item.reason || '-'}
                                  {item.status === 'reverted' && (
                                    <div className='text-rose-600 dark:text-rose-400'>
                                      撤因：{item.revert_reason || '强制冲正'} (
                                      {item.reverted_by_username})
                                    </div>
                                  )}
                                </TableCell>
                                <TableCell>
                                  {item.status === 'applied' ? (
                                    <Badge variant='outline'>已入账</Badge>
                                  ) : (
                                    <Badge variant='destructive'>已撤销</Badge>
                                  )}
                                </TableCell>
                                <TableCell className='text-right'>
                                  {item.status === 'applied' ? (
                                    <Button
                                      variant='destructive'
                                      size='sm'
                                      onClick={() => void handleOpenRevert(item)}
                                    >
                                      <RotateCcw className='mr-1 size-3.5' />
                                      撤销
                                    </Button>
                                  ) : (
                                    <span className='text-xs text-muted-foreground'>
                                      {formatTs(item.reverted_at)}
                                    </span>
                                  )}
                                </TableCell>
                              </TableRow>
                            )
                          })}
                      </TableBody>
                    </Table>
                  </div>

                  <div className='flex items-center justify-between text-xs text-muted-foreground'>
                    <span>共 {logsTotal} 条审计记录</span>
                    <div className='flex gap-2'>
                      <Button
                        variant='outline'
                        size='sm'
                        disabled={logsPage <= 1}
                        onClick={() => setLogsPage((p) => Math.max(1, p - 1))}
                      >
                        上一页
                      </Button>
                      <Button
                        variant='outline'
                        size='sm'
                        disabled={logsPage * 20 >= logsTotal}
                        onClick={() => setLogsPage((p) => p + 1)}
                      >
                        下一页
                      </Button>
                    </div>
                  </div>
                </CardContent>
              </Card>
            </TabsContent>

            {/* Tab 2: Bot Clients */}
            <TabsContent value='clients' className='space-y-4'>
              <Card>
                <CardHeader className='flex flex-row items-center justify-between'>
                  <div>
                    <CardTitle>已登记 Bot 客户端与白名单</CardTitle>
                    <CardDescription>
                      每个 NA 实例独立签发 HMAC 密钥、服务端管理员 QQ/Qbob 白名单及单 Bot 每日掉落上限
                    </CardDescription>
                  </div>
                  <Button size='sm' onClick={openCreateClient}>
                    <Plus className='mr-1.5 size-4' />
                    登记新 Bot
                  </Button>
                </CardHeader>
                <CardContent>
                  <div className='rounded-md border'>
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>Bot ID / 名称</TableHead>
                          <TableHead>权限范围</TableHead>
                          <TableHead>服务端管理员白名单</TableHead>
                          <TableHead>单 Bot 日掉落上限</TableHead>
                          <TableHead>状态 / 心跳</TableHead>
                          <TableHead className='text-right'>操作</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {clients.length === 0 ? (
                          <TableRow>
                            <TableCell
                              colSpan={6}
                              className='py-8 text-center text-muted-foreground'
                            >
                              尚未登记任何 Bot 客户端，点击右上角「登记新 Bot」创建
                            </TableCell>
                          </TableRow>
                        ) : (
                          clients.map((c) => (
                            <TableRow key={c.id}>
                              <TableCell className='text-xs'>
                                <div className='font-mono font-semibold'>
                                  {c.bot_id}
                                </div>
                                <div className='text-muted-foreground'>
                                  {c.name}
                                </div>
                              </TableCell>
                              <TableCell className='space-x-1'>
                                {(c.scopes ?? []).map((s) => (
                                  <Badge
                                    key={s}
                                    variant='secondary'
                                    className='text-[11px]'
                                  >
                                    {s}
                                  </Badge>
                                ))}
                              </TableCell>
                              <TableCell className='font-mono text-xs'>
                                {(c.allowed_admin_identities ?? []).length > 0
                                  ? c.allowed_admin_identities.join(', ')
                                  : '（未配置，禁止资金管理）'}
                              </TableCell>
                              <TableCell className='text-xs tabular-nums'>
                                {c.daily_drop_quota_limit > 0
                                  ? fmtAmount(
                                      c.daily_drop_quota_limit / quotaPerUnit
                                    )
                                  : '跟随全站总上限'}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <Badge
                                  variant={c.enabled ? 'outline' : 'secondary'}
                                >
                                  {c.enabled ? '启用中' : '已停用'}
                                </Badge>
                                <div className='mt-1 text-muted-foreground'>
                                  {c.last_seen_at
                                    ? formatTs(c.last_seen_at)
                                    : '从未连接'}
                                </div>
                              </TableCell>
                              <TableCell className='space-x-1.5 text-right'>
                                <Button
                                  variant='outline'
                                  size='sm'
                                  onClick={() => openEditClient(c)}
                                >
                                  编辑
                                </Button>
                                <Button
                                  variant='outline'
                                  size='sm'
                                  onClick={() => void handleRotateSecret(c)}
                                >
                                  <KeyRound className='mr-1 size-3.5' />
                                  轮换密钥
                                </Button>
                                <Button
                                  variant='destructive'
                                  size='sm'
                                  onClick={() => void handleDeleteClient(c)}
                                >
                                  <Trash2 className='size-3.5' />
                                </Button>
                              </TableCell>
                            </TableRow>
                          ))
                        )}
                      </TableBody>
                    </Table>
                  </div>
                </CardContent>
              </Card>
            </TabsContent>

            {/* Tab 3: Quota & Rules Settings */}
            <TabsContent value='settings' className='space-y-4'>
              {settings && (
                <Card>
                  <CardHeader>
                    <CardTitle className='flex items-center gap-2'>
                      <SlidersHorizontal className='size-4' />
                      全局配额与风控策略
                    </CardTitle>
                    <CardDescription>
                      所有金额直接按站内余额（¥ / $ 1:1 数值口径）填写，系统自动换算，无需手算 NewAPI 内部额度
                    </CardDescription>
                  </CardHeader>
                  <CardContent className='space-y-5'>
                    <div className='flex items-center justify-between rounded-lg border p-3'>
                      <div>
                        <div className='font-medium'>启用 Bot 运维与互动接口总开关</div>
                        <div className='text-xs text-muted-foreground'>
                          关闭后立即熔断全部 /api/bot-ops/v1/* 请求
                        </div>
                      </div>
                      <Switch
                        checked={settings.enabled}
                        onCheckedChange={(v) =>
                          setSettings({ ...settings, enabled: v })
                        }
                      />
                    </div>

                    <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-3'>
                      <div className='space-y-1.5'>
                        <Label>单笔管理员操作硬上限（站内余额 ¥）</Label>
                        <Input
                          type='number'
                          step='0.01'
                          min='0.01'
                          value={amountDrafts.maxSingleAdmin}
                          onChange={(e) =>
                            setAmountDrafts((d) => ({
                              ...d,
                              maxSingleAdmin: e.target.value,
                            }))
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>全站每日随机掉落总上限（站内余额 ¥）</Label>
                        <Input
                          type='number'
                          step='0.01'
                          min='0'
                          value={amountDrafts.globalDailyDrop}
                          onChange={(e) =>
                            setAmountDrafts((d) => ({
                              ...d,
                              globalDailyDrop: e.target.value,
                            }))
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>单人每日最多掉落次数</Label>
                        <Input
                          type='number'
                          value={settings.drop_user_daily_max_count}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              drop_user_daily_max_count:
                                Number.parseInt(e.target.value, 10) || 1,
                            })
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>单次随机掉落最小额（站内余额 ¥）</Label>
                        <Input
                          type='number'
                          step='0.01'
                          min='0.01'
                          value={amountDrafts.dropMin}
                          onChange={(e) =>
                            setAmountDrafts((d) => ({
                              ...d,
                              dropMin: e.target.value,
                            }))
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>单次随机掉落最大额（站内余额 ¥）</Label>
                        <Input
                          type='number'
                          step='0.01'
                          min='0.01'
                          value={amountDrafts.dropMax}
                          onChange={(e) =>
                            setAmountDrafts((d) => ({
                              ...d,
                              dropMax: e.target.value,
                            }))
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>个人掉落冷却（秒）</Label>
                        <Input
                          type='number'
                          value={settings.drop_user_cooldown_sec}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              drop_user_cooldown_sec:
                                Number.parseInt(e.target.value, 10) || 0,
                            })
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>同群掉落冷却（秒）</Label>
                        <Input
                          type='number'
                          value={settings.drop_group_cooldown_sec}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              drop_group_cooldown_sec:
                                Number.parseInt(e.target.value, 10) || 0,
                            })
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>自助换绑冷却期（天）</Label>
                        <Input
                          type='number'
                          value={settings.rebind_cooldown_days}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              rebind_cooldown_days:
                                Number.parseInt(e.target.value, 10) || 0,
                            })
                          }
                        />
                      </div>
                      <div className='space-y-1.5'>
                        <Label>一次性绑定口令有效期（秒）</Label>
                        <Input
                          type='number'
                          value={settings.bind_token_ttl_seconds}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              bind_token_ttl_seconds:
                                Number.parseInt(e.target.value, 10) || 600,
                            })
                          }
                        />
                      </div>
                    </div>

                    <div className='space-y-3 rounded-lg border p-3'>
                      <div className='flex items-center justify-between'>
                        <div>
                          <div className='font-medium'>
                            Bot 群聊签到独立设置奖励范围（按站内余额 ¥）
                          </div>
                          <div className='text-xs text-muted-foreground'>
                            开启后直接按下方站内余额（¥ / $ 1:1）发放群签到奖励；关闭则跟随 NewAPI 站点默认签到配置。无论开关与否，群签到始终与网页签到共享每日 1 次冷却
                          </div>
                        </div>
                        <Switch
                          checked={!settings.group_checkin_follow_site}
                          onCheckedChange={(independent) =>
                            setSettings({
                              ...settings,
                              group_checkin_follow_site: !independent,
                            })
                          }
                        />
                      </div>
                      <div className='grid gap-4 sm:grid-cols-2'>
                        <div className='space-y-1.5'>
                          <Label>群签到最小奖励（站内余额 ¥）</Label>
                          <Input
                            type='number'
                            step='0.01'
                            min='0'
                            disabled={settings.group_checkin_follow_site}
                            placeholder='例如 0.10'
                            value={amountDrafts.groupCheckinMin}
                            onChange={(e) =>
                              setAmountDrafts((d) => ({
                                ...d,
                                groupCheckinMin: e.target.value,
                              }))
                            }
                          />
                        </div>
                        <div className='space-y-1.5'>
                          <Label>群签到最大奖励（站内余额 ¥）</Label>
                          <Input
                            type='number'
                            step='0.01'
                            min='0'
                            disabled={settings.group_checkin_follow_site}
                            placeholder='例如 1.00'
                            value={amountDrafts.groupCheckinMax}
                            onChange={(e) =>
                              setAmountDrafts((d) => ({
                                ...d,
                                groupCheckinMax: e.target.value,
                              }))
                            }
                          />
                        </div>
                      </div>
                      <div className='text-xs text-muted-foreground'>
                        {settings.group_checkin_follow_site
                          ? '当前已关闭独立奖励，群签到将沿用站点系统设置的默认签到范围；打开上方开关即可按站内余额（¥）单独控制。'
                          : '示例：填 0.50 到 2.00，即群友每日 /签到 随机获得 站内 ¥0.50 ~ ¥2.00（精确到 ¥0.01）。'}
                      </div>
                    </div>

                    <div className='flex justify-end'>
                      <Button
                        onClick={() => void handleSaveSettings()}
                        disabled={savingSettings}
                      >
                        <Save className='mr-1.5 size-4' />
                        {savingSettings ? '保存中...' : '保存策略'}
                      </Button>
                    </div>
                  </CardContent>
                </Card>
              )}
            </TabsContent>

            {/* Tab 4: User Bindings */}
            <TabsContent value='bindings' className='space-y-4'>
              <Card>
                <CardHeader>
                  <CardTitle className='flex items-center gap-2'>
                    <Link2 className='size-4' />
                    QQ / Qbob 跨协议账号绑定管理
                  </CardTitle>
                  <CardDescription>
                    共 {bindingsTotal} 条记录；管理员强制解绑将同时清空该槽位的 7 天换绑冷却
                  </CardDescription>
                </CardHeader>
                <CardContent className='space-y-4'>
                  <div className='flex flex-wrap gap-2'>
                    <Input
                      placeholder='搜索平台 ID / 用户名 / 邮箱...'
                      value={bindingKeyword}
                      onChange={(e) => setBindingKeyword(e.target.value)}
                      className='w-64'
                    />
                    <select
                      className='h-9 rounded-md border border-input bg-background px-3 text-sm'
                      value={bindingProtocol}
                      onChange={(e) => setBindingProtocol(e.target.value)}
                    >
                      <option value=''>全部协议</option>
                      <option value='qq'>QQ (NapCat / SnowLuma)</option>
                      <option value='qbob'>Qbob 官方机器人</option>
                    </select>
                    <Button
                      variant='outline'
                      size='sm'
                      onClick={() => void loadBindings()}
                    >
                      查询
                    </Button>
                  </div>

                  <div className='rounded-md border'>
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>站点用户</TableHead>
                          <TableHead>协议槽位</TableHead>
                          <TableHead>平台 ID</TableHead>
                          <TableHead>状态 / 绑定时间</TableHead>
                          <TableHead className='text-right'>操作</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {bindings.length === 0 ? (
                          <TableRow>
                            <TableCell
                              colSpan={5}
                              className='py-8 text-center text-muted-foreground'
                            >
                              暂无账号绑定记录
                            </TableCell>
                          </TableRow>
                        ) : (
                          bindings.map((b) => (
                            <TableRow key={b.id}>
                              <TableCell className='text-xs'>
                                <div className='font-medium'>
                                  UID #{b.user_id} · {b.username}
                                </div>
                                <div className='text-muted-foreground'>
                                  {b.masked_email}
                                </div>
                              </TableCell>
                              <TableCell>
                                <Badge variant='outline'>
                                  {b.protocol.toUpperCase()}
                                </Badge>
                              </TableCell>
                              <TableCell className='font-mono text-xs'>
                                {b.platform_user_id}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <Badge
                                  variant={
                                    b.status === 'active'
                                      ? 'default'
                                      : 'secondary'
                                  }
                                >
                                  {b.status === 'active' ? '绑定中' : '已解绑'}
                                </Badge>
                                <div className='mt-1 text-muted-foreground'>
                                  {formatTs(b.bound_at)}
                                </div>
                              </TableCell>
                              <TableCell className='text-right'>
                                {b.status === 'active' && (
                                  <Button
                                    variant='destructive'
                                    size='sm'
                                    onClick={() => void handleForceUnbind(b)}
                                  >
                                    <Unlink className='mr-1 size-3.5' />
                                    强解
                                  </Button>
                                )}
                              </TableCell>
                            </TableRow>
                          ))
                        )}
                      </TableBody>
                    </Table>
                  </div>
                </CardContent>
              </Card>
            </TabsContent>
          </Tabs>
        </div>

        {/* Rollback Confirmation Modal with Balance Preview */}
        <Dialog open={revertOpen} onOpenChange={setRevertOpen}>
          <DialogContent className='sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle className='flex items-center gap-2'>
                <ShieldAlert className='size-5 text-destructive' />
                {revertPreview?.is_admin_bind
                  ? '确认撤销管理员代绑'
                  : '确认撤销并原额扣回/退回'}
              </DialogTitle>
              <DialogDescription>
                {revertPreview?.is_admin_bind
                  ? `单号：${revertPreview?.op_id} · 撤销后将解除该群友的账号绑定并清零换绑冷却，不涉及余额变动`
                  : `单号：${revertPreview?.op_id} · 撤销后不可恢复，将按原变动金额原路退回或扣回（余额不足时直接扣成负余额）`}
              </DialogDescription>
            </DialogHeader>

            {revertPreview && (
              <div className='space-y-4'>
                {(revertPreview.target_will_be_negative ||
                  revertPreview.peer_will_be_negative) && (
                  <Alert variant='destructive'>
                    <AlertTriangle className='size-4' />
                    <AlertTitle>注意：撤销后对方余额将变为负数</AlertTitle>
                    <AlertDescription>
                      对方已花掉部分额度，撤销仍会按原金额全额扣回，使余额进入欠费（负余额）状态，确保账本完全对齐。
                    </AlertDescription>
                  </Alert>
                )}

                {revertPreview.is_admin_bind ? (
                  <div className='space-y-1.5 rounded-lg border bg-muted/40 p-3 text-sm'>
                    <div className='flex justify-between'>
                      <span className='text-muted-foreground'>目标站点账号</span>
                      <span className='font-medium'>
                        UID #{revertPreview.target_user_id} (
                        {revertPreview.target_username})
                      </span>
                    </div>
                    <div className='flex justify-between'>
                      <span className='text-muted-foreground'>待解除绑定</span>
                      <span className='font-mono font-semibold text-violet-600 dark:text-violet-400'>
                        {(revertPreview.binding_protocol || 'qq').toUpperCase()}:
                        {revertPreview.masked_platform_id || '-'}
                      </span>
                    </div>
                  </div>
                ) : (
                <div className='space-y-2 rounded-lg border bg-muted/40 p-3 text-sm'>
                  <div className='flex justify-between'>
                    <span className='text-muted-foreground'>
                      UID #{revertPreview.target_user_id} ({revertPreview.target_username})
                    </span>
                    <span className='font-mono font-semibold'>
                      {fmtAmount(revertPreview.target_current_amount)} →{' '}
                      <span
                        className={
                          revertPreview.target_will_be_negative
                            ? 'text-destructive'
                            : 'text-emerald-600'
                        }
                      >
                        {fmtAmount(revertPreview.target_projected_amount)}
                      </span>
                    </span>
                  </div>
                  {revertPreview.peer_user_id &&
                    revertPreview.peer_user_id > 0 && (
                      <div className='flex justify-between'>
                        <span className='text-muted-foreground'>
                          对手方 UID #{revertPreview.peer_user_id} (
                          {revertPreview.peer_username})
                        </span>
                        <span className='font-mono font-semibold'>
                          {fmtAmount(revertPreview.peer_current_amount ?? 0)} →{' '}
                          <span
                            className={
                              revertPreview.peer_will_be_negative
                                ? 'text-destructive'
                                : 'text-emerald-600'
                            }
                          >
                            {fmtAmount(
                              revertPreview.peer_projected_amount ?? 0
                            )}
                          </span>
                        </span>
                      </div>
                    )}
                </div>
                )}

                {revertPreview.is_same_day_random_drop && (
                  <label className='flex items-center gap-2 text-sm'>
                    <Checkbox
                      checked={refundDailyDrop}
                      onCheckedChange={(v) => setRefundDailyDrop(Boolean(v))}
                    />
                    同时退回今日随机掉落配额池
                  </label>
                )}

                {revertPreview.is_group_checkin && (
                  <label className='flex items-center gap-2 text-sm'>
                    <Checkbox
                      checked={resetCheckin}
                      onCheckedChange={(v) => setResetCheckin(Boolean(v))}
                    />
                    同时重置该用户今日签到资格（默认保留已签到防重签）
                  </label>
                )}

                <div className='space-y-1.5'>
                  <Label>撤销原因（写入审计日志）</Label>
                  <Input
                    placeholder='例如：充错账号 / 异常刷掉落冲正'
                    value={revertReason}
                    onChange={(e) => setRevertReason(e.target.value)}
                  />
                </div>
              </div>
            )}

            <DialogFooter>
              <Button variant='outline' onClick={() => setRevertOpen(false)}>
                取消
              </Button>
              <Button
                variant='destructive'
                disabled={reverting}
                onClick={() => void handleConfirmRevert()}
              >
                {reverting ? '撤销处理中...' : '确认撤销'}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Create / Edit Bot Client Dialog */}
        <Dialog open={clientDialogOpen} onOpenChange={setClientDialogOpen}>
          <DialogContent className='sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle>
                {editingClient ? '编辑 Bot 客户端' : '登记新 Bot 客户端'}
              </DialogTitle>
              <DialogDescription>
                管理员白名单格式：qq:真实QQ号 或 qbob:appid:15位虚拟ID（每行一条）
              </DialogDescription>
            </DialogHeader>
            <div className='space-y-3'>
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label>Bot ID（唯一标识）</Label>
                  <Input
                    disabled={Boolean(editingClient)}
                    placeholder='例如 gz-kolo-8021'
                    value={clientBotId}
                    onChange={(e) => setClientBotId(e.target.value)}
                  />
                </div>
                <div className='space-y-1'>
                  <Label>显示名称</Label>
                  <Input
                    placeholder='例如 广州可洛主实例'
                    value={clientName}
                    onChange={(e) => setClientName(e.target.value)}
                  />
                </div>
              </div>

              <div className='flex items-center justify-between rounded-md border p-2.5'>
                <Label>启用该客户端</Label>
                <Switch
                  checked={clientEnabled}
                  onCheckedChange={setClientEnabled}
                />
              </div>

              <div className='space-y-1.5'>
                <Label>允许调用的能力范围</Label>
                <div className='flex flex-wrap gap-3'>
                  {ALL_SCOPES.map((s) => (
                    <label
                      key={s.id}
                      className='flex items-center gap-1.5 text-xs'
                    >
                      <Checkbox
                        checked={clientScopes.includes(s.id)}
                        onCheckedChange={(checked) => {
                          if (checked) {
                            setClientScopes((prev) =>
                              prev.includes(s.id) ? prev : [...prev, s.id]
                            )
                          } else {
                            setClientScopes((prev) =>
                              prev.filter((x) => x !== s.id)
                            )
                          }
                        }}
                      />
                      {s.label}
                    </label>
                  ))}
                </div>
              </div>

              <div className='space-y-1'>
                <Label>服务端管理员白名单（双保险，绝不认 NA 管理员）</Label>
                <Textarea
                  rows={3}
                  placeholder={'qq:2638412579\nqbob:102030:987654321012345'}
                  value={clientAdminIdsText}
                  onChange={(e) => setClientAdminIdsText(e.target.value)}
                />
              </div>

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label>单 Bot 每日掉落上限（¥，0=跟随全站）</Label>
                  <Input
                    type='number'
                    step='0.01'
                    value={clientDailyDropAmount}
                    onChange={(e) => setClientDailyDropAmount(e.target.value)}
                  />
                </div>
                <div className='space-y-1'>
                  <Label>备注</Label>
                  <Input
                    value={clientRemark}
                    onChange={(e) => setClientRemark(e.target.value)}
                  />
                </div>
              </div>

              <div className='space-y-1'>
                <Label>允许来源 IP/CIDR（留空不限制）</Label>
                <Input
                  placeholder='多个用逗号分隔，例如 192.168.31.42, 1.2.3.4/32'
                  value={clientIPsText}
                  onChange={(e) => setClientIPsText(e.target.value)}
                />
              </div>
            </div>
            <DialogFooter>
              <Button
                variant='outline'
                onClick={() => setClientDialogOpen(false)}
              >
                取消
              </Button>
              <Button onClick={() => void handleSaveClient()}>保存</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* One-time Secret Reveal Dialog */}
        <Dialog
          open={Boolean(revealedSecret)}
          onOpenChange={(open) => {
            if (!open) setRevealedSecret(null)
          }}
        >
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>Bot HMAC 密钥（仅展示这一次）</DialogTitle>
              <DialogDescription>
                请立即复制并填入广州 NA 插件配置中，关闭弹窗后无法再次查看明文。
              </DialogDescription>
            </DialogHeader>
            {revealedSecret && (
              <div className='space-y-2 rounded-lg border bg-muted p-3 font-mono text-xs break-all'>
                <div>Bot ID: {revealedSecret.botId}</div>
                <div className='font-semibold text-primary'>
                  Secret: {revealedSecret.secret}
                </div>
              </div>
            )}
            <DialogFooter>
              <Button
                variant='outline'
                onClick={() => {
                  if (revealedSecret) {
                    void navigator.clipboard.writeText(revealedSecret.secret)
                    toast.success('已复制 Secret 到剪贴板')
                  }
                }}
              >
                <Copy className='mr-1.5 size-4' />
                复制密钥
              </Button>
              <Button onClick={() => setRevealedSecret(null)}>我已保存</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
