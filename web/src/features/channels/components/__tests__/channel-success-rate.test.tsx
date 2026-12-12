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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, test } from 'vitest'

import type { TagRow } from '../../lib'
import { channelSchema, type Channel } from '../../types'
import {
  ChannelSuccessRateCell,
  ChannelSuccessRateContext,
  formatSuccessRate,
  getSuccessRateVariant,
  resolveChannelSuccessRate,
} from '../channel-success-rate'

function makeChannel(id: number): Channel {
  return channelSchema.parse({
    id,
    type: 1,
    key: `key-${id}`,
    name: `channel-${id}`,
    status: 1,
    created_time: 1,
    test_time: 0,
    response_time: 120,
    balance_updated_time: 0,
  })
}

describe('channel success rate helpers', () => {
  test('never rounds up to 100% when errors are present', () => {
    expect(formatSuccessRate(100, 0)).toBe('100%')
    expect(formatSuccessRate(99.98, 1)).toBe('99.9%')
    expect(formatSuccessRate(96.44, 4)).toBe('96.4%')
    expect(formatSuccessRate(0, 5)).toBe('0%')
  })

  test('maps thresholds consistently with availability levels', () => {
    expect(getSuccessRateVariant(99)).toBe('success')
    expect(getSuccessRateVariant(95)).toBe('light-green')
    expect(getSuccessRateVariant(80)).toBe('warning')
    expect(getSuccessRateVariant(79.9)).toBe('danger')
  })

  test('aggregates tag rows weighted by request volume', () => {
    const tagRow = {
      ...makeChannel(1),
      id: -1,
      _isTagRow: true,
      children: [makeChannel(1), makeChannel(2)],
    } as TagRow
    const stat = resolveChannelSuccessRate(tagRow, {
      '1': {
        success: 99,
        errors: 1,
        success_rate: 99,
        last_success_at: 200,
        last_error_at: 100,
      },
      '2': {
        success: 1,
        errors: 9,
        success_rate: 10,
        last_success_at: 150,
        last_error_at: 250,
      },
    })
    expect(stat).toEqual({
      success: 100,
      errors: 10,
      success_rate: (100 * 100) / 110,
      last_success_at: 200,
      last_error_at: 250,
    })
  })
})

describe('ChannelSuccessRateCell', () => {
  test('renders formatted badge and breakdown tooltip', async () => {
    const user = userEvent.setup()
    render(
      <ChannelSuccessRateContext.Provider
        value={{
          windowHours: 24,
          errorLogEnabled: true,
          channels: {
            '42': {
              success: 95,
              errors: 5,
              success_rate: 95,
              last_success_at: 0,
              last_error_at: 0,
            },
          },
        }}
      >
        <ChannelSuccessRateCell channel={makeChannel(42)} />
      </ChannelSuccessRateContext.Provider>
    )

    const badge = screen.getByText('95.0%')
    await user.hover(badge)
    expect(await screen.findByText('Success: 95')).toBeInTheDocument()
    expect(screen.getByText('Errors: 5')).toBeInTheDocument()
    expect(screen.getByText('Total: 100')).toBeInTheDocument()
  })

  test('hides misleading 100% when error logging is disabled', async () => {
    const user = userEvent.setup()
    render(
      <ChannelSuccessRateContext.Provider
        value={{
          windowHours: 24,
          errorLogEnabled: false,
          channels: {
            '42': {
              success: 50,
              errors: 0,
              success_rate: 100,
              last_success_at: 0,
              last_error_at: 0,
            },
          },
        }}
      >
        <ChannelSuccessRateCell channel={makeChannel(42)} />
      </ChannelSuccessRateContext.Provider>
    )

    expect(screen.queryByText('100%')).not.toBeInTheDocument()
    await user.hover(screen.getByText('-'))
    expect(
      await screen.findByText(/Error logging is disabled/i)
    ).toBeInTheDocument()
  })
})
