/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/
import { Bot, Copy, KeyRound, Unlink } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  createUserBotBindToken,
  getUserBotBindingStatus,
  unbindUserBotProtocol,
} from '@/features/bot-audit/api'
import type {
  UserBotBindTokenData,
  UserBotBindingStatus,
} from '@/features/bot-audit/types'

export function BotBindingCard() {
  const [status, setStatus] = useState<UserBotBindingStatus | null>(null)
  const [tokenData, setTokenData] = useState<UserBotBindTokenData | null>(null)
  const [remainingSec, setRemainingSec] = useState(0)
  const [loading, setLoading] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const res = await getUserBotBindingStatus()
      if (res.success && res.data) {
        setStatus(res.data)
      }
    } catch {
      // ignore silently if feature disabled
    }
  }, [])

  useEffect(() => {
    void refresh()
  }, [refresh])

  useEffect(() => {
    if (!tokenData) {
      setRemainingSec(0)
      return
    }
    const tick = () => {
      const rem = Math.max(
        0,
        tokenData.expires_at - Math.floor(Date.now() / 1000)
      )
      setRemainingSec(rem)
      if (rem === 0) setTokenData(null)
    }
    tick()
    const id = window.setInterval(tick, 1000)
    return () => window.clearInterval(id)
  }, [tokenData])

  if (!status || !status.enabled) {
    return null
  }

  const handleGenerateToken = async () => {
    setLoading(true)
    try {
      const res = await createUserBotBindToken()
      if (!res.success || !res.data) {
        toast.error(res.message || '生成绑定口令失败')
        return
      }
      setTokenData(res.data)
      toast.success('一次性绑定口令已生成，请在群聊或私聊发送给 Bot')
    } catch {
      toast.error('生成一次性绑定口令失败')
    } finally {
      setLoading(false)
    }
  }

  const handleUnbind = async (protocol: 'qq' | 'qbob') => {
    try {
      const res = await unbindUserBotProtocol(protocol)
      if (!res.success) {
        toast.error(res.message || '解绑失败')
        return
      }
      toast.success(`已解除 ${protocol.toUpperCase()} 绑定`)
      void refresh()
    } catch {
      toast.error('解绑失败')
    }
  }

  return (
    <Card>
      <CardHeader className='pb-3'>
        <CardTitle className='flex items-center gap-2 text-base'>
          <Bot className='size-4 text-primary' />
          QQ / Bot 群聊互动绑定
        </CardTitle>
        <CardDescription>
          绑定后可在群内打卡签到与接收 Bot 随机掉落；QQ 与 Qbob 官方机器人支持跨协议共存
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-4'>
        <div className='space-y-2'>
          {status.slots.map((slot) => (
            <div
              key={slot.protocol}
              className='flex items-center justify-between rounded-lg border p-2.5 text-xs'
            >
              <div>
                <div className='font-medium'>
                  {slot.protocol === 'qq'
                    ? 'QQ 账号 (NapCat / SnowLuma)'
                    : 'Qbob 官方机器人'}
                </div>
                <div className='text-muted-foreground'>
                  {slot.bound
                    ? `已绑定：${slot.masked_platform_id}`
                    : '未绑定'}
                </div>
              </div>
              {slot.bound ? (
                <Button
                  variant='outline'
                  size='sm'
                  onClick={() => void handleUnbind(slot.protocol)}
                >
                  <Unlink className='mr-1 size-3.5' />
                  解绑
                </Button>
              ) : (
                <Badge variant='secondary'>空闲槽位</Badge>
              )}
            </div>
          ))}
        </div>

        {!status.has_email ? (
          <div className='rounded-md border border-amber-500/30 bg-amber-500/10 p-2.5 text-xs text-amber-700 dark:text-amber-300'>
            请先在左侧个人资料中绑定邮箱，之后即可生成一次性 Bot 绑定口令。
          </div>
        ) : (
          <div className='space-y-2.5'>
            <Button
              className='w-full'
              variant='secondary'
              disabled={loading}
              onClick={() => void handleGenerateToken()}
            >
              <KeyRound className='mr-1.5 size-4' />
              {loading ? '生成中...' : '生成一次性绑定口令'}
            </Button>

            {tokenData && (
              <div className='space-y-2 rounded-lg border bg-muted/60 p-3'>
                <div className='flex items-center justify-between'>
                  <span className='font-mono text-base font-bold tracking-wider text-primary'>
                    {tokenData.token}
                  </span>
                  <Button
                    variant='ghost'
                    size='sm'
                    onClick={() => {
                      void navigator.clipboard.writeText(
                        `/绑定 ${tokenData.token}`
                      )
                      toast.success(`已复制指令：/绑定 ${tokenData.token}`)
                    }}
                  >
                    <Copy className='mr-1 size-3.5' />
                    复制指令
                  </Button>
                </div>
                <div className='text-xs text-muted-foreground'>
                  在群内或私聊发 <code className='font-mono'>/绑定 {tokenData.token}</code> 即可完成绑定（无需暴露邮箱，单次有效，剩余 {remainingSec}s）
                </div>
              </div>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
