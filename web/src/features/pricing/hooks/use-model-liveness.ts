/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import axios from 'axios'
import { useCallback, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useAuthStore } from '@/stores/auth-store'

import { testPricingModel } from '../api'
import type { ModelLivenessResult } from '../types'

export type ModelLivenessEntry = {
  status: 'loading' | 'done' | 'error'
  result?: ModelLivenessResult
  error?: string
  updatedAt: number
}

export function getModelLivenessKey(model: string, group: string): string {
  return `${model}\0${group}`
}

export function useModelLiveness() {
  const { t } = useTranslation()
  const [entries, setEntries] = useState<Record<string, ModelLivenessEntry>>(
    () => ({})
  )
  const [lastTestedGroupByModel, setLastTestedGroupByModel] = useState<
    Record<string, string>
  >(() => ({}))
  const inFlightRef = useRef<Set<string>>(new Set())

  const runTest = useCallback(
    async (model: string, group: string) => {
      const normalizedModel = model.trim()
      const normalizedGroup = group.trim()
      if (!normalizedModel || !normalizedGroup) return

      const key = getModelLivenessKey(normalizedModel, normalizedGroup)
      if (inFlightRef.current.has(key)) return
      inFlightRef.current.add(key)

      setLastTestedGroupByModel((prev) =>
        prev[normalizedModel] === normalizedGroup
          ? prev
          : { ...prev, [normalizedModel]: normalizedGroup }
      )
      setEntries((prev) => ({
        ...prev,
        [key]: {
          status: 'loading',
          result: prev[key]?.result,
          updatedAt: Date.now(),
        },
      }))

      try {
        const response = await testPricingModel({
          model: normalizedModel,
          group: normalizedGroup,
        })
        if (!response?.success || !response.data) {
          const message =
            (response?.message && t(response.message)) ||
            t('Liveness check failed')
          setEntries((prev) => ({
            ...prev,
            [key]: {
              status: 'error',
              result: prev[key]?.result,
              error: message,
              updatedAt: Date.now(),
            },
          }))
          toast.error(message)
          return
        }
        const data = response.data
        setEntries((prev) => ({
          ...prev,
          [key]: {
            status: 'done',
            result: data,
            updatedAt: Date.now(),
          },
        }))
        if (typeof data.remaining_quota === 'number') {
          const authState = useAuthStore.getState().auth
          if (authState.user) {
            authState.setUser({
              ...authState.user,
              quota: data.remaining_quota,
              used_quota:
                typeof authState.user.used_quota === 'number'
                  ? authState.user.used_quota + (data.total_quota || 0)
                  : authState.user.used_quota,
            })
          }
        }
      } catch (err) {
        let message = t('Liveness check failed')
        if (axios.isAxiosError(err)) {
          const status = err.response?.status
          const errorCode =
            typeof err.response?.data?.error_code === 'string'
              ? err.response.data.error_code
              : ''
          const serverMsg =
            typeof err.response?.data?.message === 'string'
              ? err.response.data.message.trim()
              : ''
          if (status === 401) {
            message = t('Please sign in to test model liveness')
          } else if (status === 429) {
            message = t('Too many liveness checks, please try again shortly')
          } else if (errorCode === 'insufficient_user_quota') {
            message = t('Insufficient balance to run model liveness check')
          } else if (status === 403) {
            message = serverMsg ? t(serverMsg) : t('Group is not available')
          } else if (err.code === 'ECONNABORTED' || status === 408) {
            message = t('Upstream request timed out')
          } else if (serverMsg) {
            message = t(serverMsg)
          }
        }
        setEntries((prev) => ({
          ...prev,
          [key]: {
            status: 'error',
            result: prev[key]?.result,
            error: message,
            updatedAt: Date.now(),
          },
        }))
        toast.error(message)
      } finally {
        inFlightRef.current.delete(key)
      }
    },
    [t]
  )

  const getEntry = useCallback(
    (model: string, group: string): ModelLivenessEntry | undefined => {
      if (!model || !group) return undefined
      return entries[getModelLivenessKey(model, group)]
    },
    [entries]
  )

  const getLastTestedGroup = useCallback(
    (model: string): string | undefined => {
      if (!model) return undefined
      return lastTestedGroupByModel[model]
    },
    [lastTestedGroupByModel]
  )

  return useMemo(
    () => ({
      entries,
      runTest,
      getEntry,
      getLastTestedGroup,
    }),
    [entries, runTest, getEntry, getLastTestedGroup]
  )
}

export type ModelLivenessController = ReturnType<typeof useModelLiveness>
