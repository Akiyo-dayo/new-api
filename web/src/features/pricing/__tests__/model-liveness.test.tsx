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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, AxiosHeaders } from 'axios'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createJSONStorage } from 'zustand/middleware'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { ModelCard } from '../components/model-card'
import { useModelLiveness } from '../hooks/use-model-liveness'
import type { PricingModel } from '../types'

function pricingModel(overrides: Partial<PricingModel> = {}): PricingModel {
  return {
    id: 1,
    model_name: 'gpt-6.3-astra',
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 2,
    enable_groups: ['hot-mix', 'fast-pool'],
    group_ratio: { 'hot-mix': 0.5, 'fast-pool': 1 },
    ...overrides,
  }
}

function Harness(props: {
  model: PricingModel
  selectedGroup?: string
  groupRatio?: Record<string, number>
}) {
  const liveness = useModelLiveness()
  return (
    <ModelCard
      model={props.model}
      selectedGroup={props.selectedGroup}
      groupRatio={props.groupRatio}
      liveness={liveness}
      onClick={vi.fn()}
    />
  )
}

const originalStorage = useSystemConfigStore.persist.getOptions().storage

beforeEach(() => {
  const storage = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
    removeItem: (key: string) => storage.delete(key),
    clear: () => storage.clear(),
    key: (index: number) => [...storage.keys()][index] ?? null,
    get length() {
      return storage.size
    },
  })
  useSystemConfigStore.persist.setOptions({
    storage: createJSONStorage(() => localStorage),
  })
  useSystemConfigStore.getState().setConfig({
    currency: { ...DEFAULT_CURRENCY_CONFIG, quotaDisplayType: 'USD' },
  })
  useAuthStore.getState().auth.setUser({
    id: 7,
    username: 'akiyo',
    role: 1,
    group: 'default',
    quota: 500000,
    used_quota: 1000,
  })
})

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset('complete')
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
  vi.unstubAllGlobals()
  useSystemConfigStore.persist.setOptions({ storage: originalStorage })
})

describe('model card liveness check', () => {
  it('blocks anonymous users without sending an API request', async () => {
    useAuthStore.getState().auth.setUser(null)
    const postSpy = vi.spyOn(api, 'post')
    const user = userEvent.setup()

    render(
      <Harness
        model={pricingModel({ enable_groups: ['hot-mix'] })}
        selectedGroup='hot-mix'
      />
    )

    await user.click(screen.getByRole('button', { name: 'Live check' }))
    expect(postSpy).not.toHaveBeenCalled()
  })

  it('directly probes the selected group, syncs caller wallet balance, and shows multi-channel breakdown with cost', async () => {
    const postSpy = vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: true,
        data: {
          model: 'gpt-6.3-astra',
          group: 'hot-mix',
          status: 'degraded',
          total_channels: 3,
          tested_channels: 3,
          healthy_channels: 2,
          unhealthy_channels: 1,
          unsupported_channels: 0,
          truncated: false,
          min_latency_ms: 420,
          avg_latency_ms: 680,
          total_quota: 500,
          remaining_quota: 499500,
          checked_at: 1797305000,
          channels: [
            { index: 1, status: 'healthy', latency_ms: 420, quota: 250 },
            { index: 2, status: 'healthy', latency_ms: 940, quota: 250 },
            {
              index: 3,
              status: 'unhealthy',
              latency_ms: 1500,
              quota: 0,
              reason: 'Upstream capacity temporarily unavailable',
            },
          ],
        },
      },
    })
    const user = userEvent.setup()

    render(<Harness model={pricingModel()} selectedGroup='hot-mix' />)

    await user.click(screen.getByRole('button', { name: 'Live check' }))

    expect(postSpy).toHaveBeenCalledWith(
      '/api/pricing/test',
      { model: 'gpt-6.3-astra', group: 'hot-mix' },
      { skipErrorHandler: true, timeout: 45000 }
    )

    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveTextContent(
        'Partially available (2/3 routes) · 420ms'
      )
    })

    // Caller wallet balance & used_quota synced immediately in auth store
    expect(useAuthStore.getState().auth.user?.quota).toBe(499500)
    expect(useAuthStore.getState().auth.user?.used_quota).toBe(1500)

    await user.click(
      screen.getByRole('button', { name: 'View channel liveness details' })
    )
    expect(await screen.findByText('Route #1')).toBeVisible()
    expect(screen.getByText('Route #2')).toBeVisible()
    expect(screen.getByText('Route #3')).toBeVisible()
    expect(screen.getByText('2 of 3 routes healthy')).toBeVisible()
    expect(screen.getByText(/Cost \$0\.001/)).toBeVisible()
    expect(
      screen.getByText('Billed to your account and recorded in usage logs')
    ).toBeVisible()
    expect(
      screen.getByText('Upstream capacity temporarily unavailable')
    ).toBeVisible()
  })

  it('opens a group picker in all-groups view for multi-group models and isolates results across group switches', async () => {
    const postSpy = vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: true,
        data: {
          model: 'gpt-6.3-astra',
          group: 'fast-pool',
          status: 'healthy',
          total_channels: 1,
          tested_channels: 1,
          healthy_channels: 1,
          unhealthy_channels: 0,
          unsupported_channels: 0,
          truncated: false,
          min_latency_ms: 1250,
          avg_latency_ms: 1250,
          total_quota: 100,
          remaining_quota: 499900,
          checked_at: 1797305000,
          channels: [
            { index: 1, status: 'healthy', latency_ms: 1250, quota: 100 },
          ],
        },
      },
    })
    const user = userEvent.setup()

    const model = pricingModel()
    const { rerender } = render(
      <Harness
        model={model}
        selectedGroup='all'
        groupRatio={{ 'hot-mix': 0.5, 'fast-pool': 1 }}
      />
    )

    await user.click(screen.getByRole('button', { name: 'Live check' }))
    expect(await screen.findByText('Select group to test')).toBeVisible()

    await user.click(screen.getByRole('button', { name: /fast-pool/ }))

    expect(postSpy).toHaveBeenCalledWith(
      '/api/pricing/test',
      { model: 'gpt-6.3-astra', group: 'fast-pool' },
      { skipErrorHandler: true, timeout: 45000 }
    )

    await waitFor(() => {
      const status = screen.getByRole('status')
      expect(status).toHaveTextContent('fast-pool')
      expect(status).toHaveTextContent('Available · 1.25s')
    })

    // Switching selectedGroup to hot-mix must NOT display fast-pool's result.
    rerender(
      <Harness
        model={model}
        selectedGroup='hot-mix'
        groupRatio={{ 'hot-mix': 0.5, 'fast-pool': 1 }}
      />
    )
    expect(screen.queryByRole('status')).not.toBeInTheDocument()

    // Switching back to fast-pool restores its tested result.
    rerender(
      <Harness
        model={model}
        selectedGroup='fast-pool'
        groupRatio={{ 'hot-mix': 0.5, 'fast-pool': 1 }}
      />
    )
    expect(screen.getByRole('status')).toHaveTextContent('Available · 1.25s')
  })

  it('shows insufficient balance error clearly when backend returns insufficient_user_quota', async () => {
    const err = new AxiosError(
      'Forbidden',
      'ERR_BAD_REQUEST',
      undefined,
      undefined,
      {
        status: 403,
        statusText: 'Forbidden',
        headers: new AxiosHeaders(),
        config: { headers: new AxiosHeaders() },
        data: {
          success: false,
          error_code: 'insufficient_user_quota',
          message: 'Insufficient balance to run model liveness check',
        },
      }
    )
    vi.spyOn(api, 'post').mockRejectedValue(err)
    const user = userEvent.setup()

    render(
      <Harness
        model={pricingModel({ enable_groups: ['hot-mix'] })}
        selectedGroup='all'
      />
    )

    await user.click(screen.getByRole('button', { name: 'Live check' }))

    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveTextContent(
        'Insufficient balance to run model liveness check'
      )
    })
  })
})
