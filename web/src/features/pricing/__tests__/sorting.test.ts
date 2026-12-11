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
import { useSearch } from '@tanstack/react-router'
import { renderHook } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { SORT_OPTIONS } from '../constants'
import { useFilters } from '../hooks/use-filters'
import { compareModelUsage, sortModels } from '../lib/filters'
import type { ModelStat, PricingModel } from '../types'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useSearch: vi.fn(() => ({})),
}))

afterEach(() => {
  vi.mocked(useSearch).mockReturnValue({})
})

function pricingModel(
  modelName: string,
  overrides: Partial<PricingModel>
): PricingModel {
  return {
    id: 1,
    model_name: modelName,
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    ...overrides,
  }
}

test('sorts a dual-use plugin model by its ordinary base token price', () => {
  // Ratio 0.25 is $0.5 / 1M input tokens; the plugin variant has no price.
  const lowExpr = pricingModel('expr-input-only', {
    billing_mode: 'tiered_expr',
    billing_expr: 'tier("base", p * 0.1)',
  })
  const midExpr = pricingModel('expr-tokens', {
    billing_mode: 'tiered_expr',
    billing_expr: 'tier("base", p * 1 + c * 10)',
  })
  const dualUse = pricingModel('dual-use', {
    model_ratio: 0.25,
    completion_ratio: 4,
    billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
    ordinary_pricing: true,
    billing_plugin_variants: [
      {
        plugin_key: 'alpha',
        plugin_name: 'Alpha',
        billing_mode: 'tiered_expr',
        billing_expr: '',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
      },
    ],
  })
  expect(
    sortModels([midExpr, lowExpr, dualUse], SORT_OPTIONS.PRICE_LOW).map(
      (m) => m.model_name
    )
  ).toEqual(['expr-input-only', 'dual-use', 'expr-tokens'])
})

describe('Chisa popularity and success-rate sorting', () => {
  const squareModels = ['beta', 'Alpha', 'delta', 'gamma'].map((name) =>
    pricingModel(name, {})
  )
  const modelStats: Record<string, ModelStat> = {
    gamma: { popularity_rank: 1, success_rate: 92 },
    beta: { popularity_rank: 2, success_rate: 99 },
    delta: { popularity_rank: 3, success_rate: null },
  }
  const nameOrder = ['Alpha', 'beta', 'delta', 'gamma']

  test.each([
    [SORT_OPTIONS.POPULAR, modelStats, ['gamma', 'beta', 'delta', 'Alpha']],
    [
      SORT_OPTIONS.SUCCESS_RATE,
      modelStats,
      ['beta', 'gamma', 'Alpha', 'delta'],
    ],
    [SORT_OPTIONS.POPULAR, undefined, nameOrder],
  ])(
    '%s orders ranked models first and falls back to name',
    (sortBy, stats, expected) => {
      expect(
        sortModels(squareModels, sortBy, stats).map((m) => m.model_name)
      ).toEqual(expected)
    }
  )

  test('defaults to popular order without a sort in the link', () => {
    const { result } = renderHook(() =>
      useFilters(squareModels, { modelStats })
    )

    expect(result.current.sortBy).toBe(SORT_OPTIONS.POPULAR)
    expect(result.current.filteredModels.map((m) => m.model_name)).toEqual([
      'gamma',
      'beta',
      'delta',
      'Alpha',
    ])
  })

  test('keeps name order for links with sort=name', () => {
    vi.mocked(useSearch).mockReturnValue({ sort: 'name' })

    const { result } = renderHook(() =>
      useFilters(squareModels, { modelStats })
    )

    expect(result.current.filteredModels.map((m) => m.model_name)).toEqual(
      nameOrder
    )
  })

  test('breaks usage ties like the server and lists unused models by name', () => {
    const rows = [
      { name: 'gamma', usage: 5 },
      { name: 'Zeta', usage: 0 },
      { name: 'Kappa', usage: 5 },
      { name: 'beta', usage: 0 },
      { name: 'delta', usage: 9 },
    ]

    // The server lists Kappa before gamma (byte order); unused models
    // follow the name sort, which puts beta before Zeta.
    expect(rows.sort(compareModelUsage).map((row) => row.name)).toEqual([
      'delta',
      'Kappa',
      'gamma',
      'beta',
      'Zeta',
    ])
  })
})
