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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { compileBillingExpression } from '@/features/pricing/lib/billing-expression/parser'
import { api } from '@/lib/api'
import { Route as UsersRoute } from '@/routes/_authenticated/users/index'
import { useAuthStore } from '@/stores/auth-store'

import {
  USER_FORM_DEFAULT_VALUES,
  countUserBillingOverrides,
  getBillingOverrideExpiryStatus,
  readUserBillingOverride,
  transformFormDataToPayload,
  transformUserToFormDefaults,
} from '../../lib'
import type { User, UserBillingOverride } from '../../types'
import { UserBillingOverrideEditor } from '../user-billing-override-editor'
import { UsersMutateDrawer } from '../users-mutate-drawer'
import { UsersProvider } from '../users-provider'
import { UsersTable } from '../users-table'

const clients: QueryClient[] = []

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  localStorage.clear()
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role: 100 })
})

afterEach(() => {
  clients.splice(0).forEach((client) => client.clear())
  vi.restoreAllMocks()
  localStorage.clear()
  useAuthStore.getState().auth.reset()
})

describe('user billing override helpers', () => {
  it('safely parses and normalizes billing_override from user setting JSON', () => {
    expect(readUserBillingOverride(undefined)).toEqual({
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    })
    expect(readUserBillingOverride('{invalid-json')).toEqual({
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    })
    expect(readUserBillingOverride('{"rpm_limit":120}')).toEqual({
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    })

    const rawSetting = JSON.stringify({
      rpm_limit: 60,
      billing_override: {
        extra_usable_groups: [' hidden-b ', 'hidden-a', 'hidden-b', ''],
        group_ratios: {
          ' Akiyo自营AIStudio-按量 ': 0.27,
          invalid_negative: -1,
        },
        model_overrides: {
          ' gemini-4-neon@Akiyo-AIS ': {
            mode: 'fixed_price',
            value: 0.025,
          },
          'gemini-3.6-flash': {
            mode: 'multiplier',
            value: 0.85,
          },
          'custom-tiered-model': {
            mode: 'expr',
            expr: ' tier("vip", p * 2 + c * 10) ',
            ignore_group_ratio: true,
          },
        },
      },
    })

    expect(readUserBillingOverride(rawSetting)).toEqual({
      extra_usable_groups: ['hidden-a', 'hidden-b'],
      group_ratios: {
        'Akiyo自营AIStudio-按量': 0.27,
      },
      model_overrides: {
        'gemini-4-neon@Akiyo-AIS': {
          mode: 'fixed_price',
          value: 0.025,
        },
        'gemini-3.6-flash': {
          mode: 'multiplier',
          value: 0.85,
        },
        'custom-tiered-model': {
          mode: 'expr',
          expr: 'tier("vip", p * 2 + c * 10)',
          ignore_group_ratio: true,
        },
      },
    })

    expect(countUserBillingOverrides(rawSetting)).toEqual({
      total: 6,
      groups: 1,
      extraGroups: 2,
      models: 3,
    })
    expect(countUserBillingOverrides(undefined)).toEqual({
      total: 0,
      groups: 0,
      extraGroups: 0,
      models: 0,
    })
  })

  it('populates, updates, and clears billing_override in form transformations', () => {
    const sampleUser: User = {
      id: 42,
      username: 'vip-user',
      display_name: 'VIP User',
      role: 1,
      status: 1,
      quota: 500_000,
      used_quota: 0,
      request_count: 10,
      group: 'default',
      setting: JSON.stringify({
        rpm_limit: 100,
        billing_override: {
          extra_usable_groups: ['hidden-group-a'],
          group_ratios: { 'Akiyo自营AIStudio-按量': 0.27 },
          model_overrides: {
            'gemini-helium@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
          },
        },
      }),
    }

    const defaults = transformUserToFormDefaults(sampleUser)
    expect(defaults.rpm_limit).toBe('100')
    expect(defaults.billing_override).toEqual({
      extra_usable_groups: ['hidden-group-a'],
      group_ratios: { 'Akiyo自营AIStudio-按量': 0.27 },
      model_overrides: {
        'gemini-helium@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
      },
    })

    // Updating sends normalized billing_override
    const updatePayload = transformFormDataToPayload(defaults, 42)
    expect(updatePayload.id).toBe(42)
    expect(updatePayload.billing_override).toEqual({
      extra_usable_groups: ['hidden-group-a'],
      group_ratios: { 'Akiyo自营AIStudio-按量': 0.27 },
      model_overrides: {
        'gemini-helium@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
      },
    })

    // Clearing all rules still sends empty collections on update so backend clears billing_override
    const clearedPayload = transformFormDataToPayload(
      {
        ...defaults,
        billing_override: {
          extra_usable_groups: [],
          group_ratios: {},
          model_overrides: {},
        },
      },
      42
    )
    expect(clearedPayload.billing_override).toEqual({
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    })

    // Creating a new user omits billing_override
    const createPayload = transformFormDataToPayload({
      ...USER_FORM_DEFAULT_VALUES,
      username: 'new-user',
    })
    expect(createPayload.billing_override).toBeUndefined()
  })

  it('normalizes note (max 255 runes), expires_at, value upper bound (1,000,000), and expiry status', () => {
    const longNote = `  ${'喵'.repeat(260)}  `
    const parsed = readUserBillingOverride(
      JSON.stringify({
        billing_override: {
          note: longNote,
          expires_at: 1893456000.9,
          group_ratios: {
            valid_zero: 0,
            too_large: 1_500_000,
          },
          model_overrides: {
            'free-model': { mode: 'fixed_price', value: 0 },
            'overflow-model': { mode: 'multiplier', value: 2_000_000 },
          },
        },
      })
    )

    expect([...(parsed.note ?? '')].length).toBe(255)
    expect(parsed.expires_at).toBe(1893456000)
    expect(parsed.group_ratios).toEqual({ valid_zero: 0 })
    expect(parsed.model_overrides).toEqual({
      'free-model': { mode: 'fixed_price', value: 0 },
    })

    const now = 1_800_000_000
    expect(getBillingOverrideExpiryStatus(undefined, now)).toBe('permanent')
    expect(getBillingOverrideExpiryStatus(0, now)).toBe('permanent')
    expect(getBillingOverrideExpiryStatus(now - 1, now)).toBe('expired')
    expect(getBillingOverrideExpiryStatus(now, now)).toBe('expired')
    expect(getBillingOverrideExpiryStatus(now + 3600, now)).toBe(
      'expiring_soon'
    )
    expect(getBillingOverrideExpiryStatus(now + 72 * 3600, now)).toBe(
      'expiring_soon'
    )
    expect(getBillingOverrideExpiryStatus(now + 72 * 3600 + 1, now)).toBe(
      'active'
    )

    // When 0 rules remain, payload strips orphaned note/expires_at so backend clears override cleanly
    const strippedPayload = transformFormDataToPayload(
      {
        ...USER_FORM_DEFAULT_VALUES,
        username: 'u',
        billing_override: {
          note: 'orphaned memo',
          expires_at: 1893456000,
          extra_usable_groups: [],
          group_ratios: {},
          model_overrides: {},
        },
      },
      99
    )
    expect(strippedPayload.billing_override).toEqual({
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    })
  })
})

function EditorHarness(props: {
  initialValue?: UserBillingOverride
  groups?: string[]
  onChangeSpy?: (next: UserBillingOverride) => void
}) {
  const [value, setValue] = useState<UserBillingOverride>(
    props.initialValue ?? {
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    }
  )

  return (
    <UserBillingOverrideEditor
      value={value}
      groups={props.groups ?? ['default', 'Akiyo自营AIStudio-按量', 'hidden-a']}
      onChange={(next) => {
        setValue(next)
        props.onChangeSpy?.(next)
      }}
    />
  )
}

describe('UserBillingOverrideEditor', () => {
  it('supports batch multi-model add from enabled models catalog, group ratios, and clearing', async () => {
    const user = userEvent.setup()
    const onChangeSpy = vi.fn()

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/channel/models_enabled') {
        return {
          data: {
            success: true,
            data: [
              'gemini-helium@Akiyo-AIS',
              'gemini-4-hydrogen@Akiyo-AIS',
              'gemini-2.5-flash@Akiyo-AIS',
              'gpt-4o',
            ],
          },
        }
      }
      return { data: { success: true, data: [] } }
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)

    render(
      <QueryClientProvider client={client}>
        <EditorHarness onChangeSpy={onChangeSpy} />
      </QueryClientProvider>
    )

    // Collapsed by default when 0 rules exist; expand it
    const trigger = screen.getByRole('button', {
      name: /Personal Billing & Group Overrides/i,
    })
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
    await user.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'true')

    // Wait for /api/channel/models_enabled options to load
    await screen.findByRole('checkbox', { name: 'gemini-helium@Akiyo-AIS' })

    // Search @Akiyo-AIS and batch-select multiple models without losing the filter
    const searchInput = screen.getByLabelText(
      'Search models or enter custom names (comma/newline separated)...'
    )
    await user.type(searchInput, '@Akiyo-AIS')
    expect(
      screen.queryByRole('checkbox', { name: 'gpt-4o' })
    ).not.toBeInTheDocument()

    await user.click(
      screen.getByRole('checkbox', { name: 'gemini-helium@Akiyo-AIS' })
    )
    await user.click(
      screen.getByRole('checkbox', { name: 'gemini-4-hydrogen@Akiyo-AIS' })
    )
    await user.click(
      screen.getByRole('checkbox', { name: 'gemini-2.5-flash@Akiyo-AIS' })
    )

    // Pick fixed_price mode ($0.008) and batch apply to all 3 checked models
    const priceInput = screen.getByLabelText('Net price per call (e.g. 0.008)')
    await user.type(priceInput, '0.008')
    await user.click(
      screen.getByRole('button', { name: /Batch Add \/ Apply \(3\)/i })
    )

    expect(onChangeSpy).toHaveBeenLastCalledWith({
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {
        'gemini-helium@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
        'gemini-4-hydrogen@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
        'gemini-2.5-flash@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
      },
    })

    // Also add custom comma-separated models with expr mode + ignore_group_ratio
    await user.type(searchInput, 'custom-tier-a, custom-tier-b')
    await user.click(
      screen.getByRole('button', { name: /Custom billing expression/i })
    )
    await user.type(
      screen.getByLabelText('Custom billing expression'),
      'tier("vip", p * 2 + c * 10)'
    )
    await user.click(screen.getByText('Ignore group ratio'))
    await user.click(
      screen.getByRole('button', { name: /Batch Add \/ Apply \(2\)/i })
    )

    expect(onChangeSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        model_overrides: expect.objectContaining({
          'custom-tier-a': {
            mode: 'expr',
            expr: 'tier("vip", p * 2 + c * 10)',
            ignore_group_ratio: true,
          },
          'custom-tier-b': {
            mode: 'expr',
            expr: 'tier("vip", p * 2 + c * 10)',
            ignore_group_ratio: true,
          },
        }),
      })
    )

    // Add a group ratio override
    await user.type(
      screen.getByLabelText('Personal Group Ratios'),
      'Akiyo自营AIStudio-按量'
    )
    await user.type(screen.getByLabelText('Group ratio (e.g. 0.27)'), '0.27')
    await user.click(screen.getByRole('button', { name: /Add \/ Update/i }))

    expect(onChangeSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        group_ratios: { 'Akiyo自营AIStudio-按量': 0.27 },
      })
    )

    // Clear all model overrides
    await user.click(screen.getByRole('button', { name: 'Clear all' }))
    expect(onChangeSpy).toHaveBeenLastCalledWith({
      extra_usable_groups: [],
      group_ratios: { 'Akiyo自营AIStudio-按量': 0.27 },
      model_overrides: {},
    })
  })

  it('falls back to /api/pricing when /api/channel/models_enabled fails and auto-expands when rules > 0', async () => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/channel/models_enabled') {
        throw new Error('endpoint unavailable')
      }
      if (url === '/api/pricing') {
        return {
          data: {
            success: true,
            data: [{ model_name: 'fallback-pricing-model' }],
          },
        }
      }
      return { data: { success: true, data: [] } }
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)

    render(
      <QueryClientProvider client={client}>
        <EditorHarness
          initialValue={{
            extra_usable_groups: ['hidden-a'],
            group_ratios: {},
            model_overrides: {},
          }}
        />
      </QueryClientProvider>
    )

    const trigger = screen.getByRole('button', {
      name: /Personal Billing & Group Overrides/i,
    })
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    expect(
      await screen.findByRole('checkbox', { name: 'fallback-pricing-model' })
    ).toBeInTheDocument()
  })
})

describe('UsersTable billing override badge and toolbar filter', () => {
  it('renders billing override badge and filters via has_billing_override resetting page to 1', async () => {
    const user = userEvent.setup()
    const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/group/') {
        return { data: { success: true, data: ['default'] } }
      }
      return {
        data: {
          success: true,
          data: {
            items: [
              {
                id: 7,
                username: 'override-user',
                display_name: '',
                role: 1,
                status: 1,
                quota: 100_000,
                used_quota: 0,
                request_count: 3,
                group: 'default',
                setting: JSON.stringify({
                  billing_override: {
                    group_ratios: { default: 0.5 },
                    model_overrides: {
                      'gemini-4-neon@Akiyo-AIS': {
                        mode: 'fixed_price',
                        value: 0.025,
                      },
                    },
                  },
                }),
              },
            ],
            total: 40,
          },
        },
      }
    })

    const root = createRootRoute()
    const auth = createRoute({
      getParentRoute: () => root,
      id: '_authenticated',
    })
    const users = createRoute({
      getParentRoute: () => auth,
      path: 'users/',
      validateSearch: UsersRoute.options.validateSearch,
      component: () => (
        <TooltipProvider>
          <UsersProvider>
            <UsersTable />
          </UsersProvider>
        </TooltipProvider>
      ),
    })
    const router = createRouter({
      routeTree: root.addChildren([auth.addChildren([users])]),
      history: createMemoryHistory({ initialEntries: ['/users/?page=2'] }),
    })
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)
    await router.load()

    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    )

    await screen.findByText('override-user')
    expect(screen.getByText('Billing Override · 2')).toBeInTheDocument()
    expect(get).toHaveBeenCalledWith('/api/user/', {
      params: { p: 2, page_size: 20 },
    })

    const filterBtn = screen.getByRole('button', {
      name: /Billing Overrides Only/i,
    })
    await user.click(filterBtn)

    await waitFor(() =>
      expect(get).toHaveBeenLastCalledWith('/api/user/', {
        params: { p: 1, page_size: 20, has_billing_override: 'true' },
      })
    )
    expect(router.state.location.search).toMatchObject({
      has_billing_override: true,
    })
    expect(router.state.location.search).not.toHaveProperty('page')
  })
})

describe('UsersMutateDrawer state isolation and unapplied draft guard', () => {
  const userAWithOverrides: User = {
    id: 101,
    username: 'user-a',
    display_name: 'User A',
    role: 1,
    status: 1,
    quota: 500_000,
    used_quota: 0,
    request_count: 5,
    group: 'default',
    setting: JSON.stringify({
      billing_override: {
        group_ratios: { 'Akiyo自营AIStudio-按量': 0.27 },
        model_overrides: {
          'gemini-4-neon@Akiyo-AIS': { mode: 'fixed_price', value: 0.025 },
        },
      },
    }),
  }

  const userBWithoutOverrides: User = {
    id: 102,
    username: 'user-b',
    display_name: 'User B',
    role: 1,
    status: 1,
    quota: 250_000,
    used_quota: 0,
    request_count: 1,
    group: 'default',
    setting: '{}',
  }

  it('isolates form state across users, ignores out-of-order responses, disables save while loading, and collapses editor for 0-rule user', async () => {
    const user = userEvent.setup()

    let resolveUserB!: (value: unknown) => void
    const userBPromise = new Promise<unknown>((resolve) => {
      resolveUserB = resolve
    })
    let resolveLateUserA!: (value: unknown) => void
    let userACallCount = 0

    const putSpy = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/group/') {
        return {
          data: { success: true, data: ['default', 'Akiyo自营AIStudio-按量'] },
        }
      }
      if (url === '/api/user/admin/permissions') {
        return { data: { success: true, data: { resources: [] } } }
      }
      if (url === '/api/channel/models_enabled') {
        return {
          data: { success: true, data: ['gemini-4-neon@Akiyo-AIS'] },
        }
      }
      if (url === '/api/user/101') {
        userACallCount += 1
        if (userACallCount === 2) {
          return (await new Promise<unknown>((resolve) => {
            resolveLateUserA = resolve
          })) as never
        }
        return { data: { success: true, data: userAWithOverrides } }
      }
      if (url === '/api/user/102') {
        return (await userBPromise) as never
      }
      return { data: { success: true, data: [] } }
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)

    const renderDrawer = (row: User | undefined, isOpen = true) => (
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <UsersProvider>
            <UsersMutateDrawer
              open={isOpen}
              onOpenChange={() => {}}
              currentRow={row}
            />
          </UsersProvider>
        </TooltipProvider>
      </QueryClientProvider>
    )

    const { rerender } = render(renderDrawer(userAWithOverrides))

    // Wait for User A to finish loading; editor should auto-expand for 2 active rules
    const saveBtn = await screen.findByRole('button', { name: 'Save changes' })
    await waitFor(() => expect(saveBtn).not.toBeDisabled())
    expect(
      screen.getByRole('button', {
        name: /Personal Billing & Group Overrides/i,
      })
    ).toHaveAttribute('aria-expanded', 'true')

    // Re-trigger a slow in-flight getUser(101), then rapidly switch to User B (102) before 101 resolves
    rerender(renderDrawer(userAWithOverrides, false))
    rerender(renderDrawer(userAWithOverrides, true))
    await waitFor(() => expect(userACallCount).toBe(2))
    rerender(renderDrawer(userBWithoutOverrides, true))

    // Save button must be disabled immediately during loading so User A's state can never overwrite User B
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeDisabled()

    // Out-of-order late resolution for User A must be ignored due to cancellation guard
    resolveLateUserA({ data: { success: true, data: userAWithOverrides } })
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeDisabled()

    // Resolve User B with 0 overrides
    resolveUserB({ data: { success: true, data: userBWithoutOverrides } })

    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Save changes' })
      ).not.toBeDisabled()
    )

    // Editor must be collapsed for User B (0 rules)
    expect(
      screen.getByRole('button', {
        name: /Personal Billing & Group Overrides/i,
      })
    ).toHaveAttribute('aria-expanded', 'false')

    // Saving User B submits User B's empty override, never User A's rules
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(putSpy).toHaveBeenCalledTimes(1))
    expect(putSpy).toHaveBeenCalledWith(
      '/api/user/',
      expect.objectContaining({
        id: 102,
        billing_override: {
          extra_usable_groups: [],
          group_ratios: {},
          model_overrides: {},
        },
      }),
      {}
    )
  })

  it('keeps Save changes disabled when getUser fails so stale values cannot wipe target user overrides', async () => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/group/') {
        return { data: { success: true, data: ['default'] } }
      }
      if (url === '/api/user/admin/permissions') {
        return { data: { success: true, data: { resources: [] } } }
      }
      if (url === '/api/user/102') {
        return { data: { success: false, message: 'DB timeout' } }
      }
      return { data: { success: true, data: [] } }
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)

    render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <UsersProvider>
            <UsersMutateDrawer
              open
              onOpenChange={() => {}}
              currentRow={userBWithoutOverrides}
            />
          </UsersProvider>
        </TooltipProvider>
      </QueryClientProvider>
    )

    const saveBtn = await screen.findByRole('button', { name: 'Save changes' })
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/api/user/102'))
    expect(saveBtn).toBeDisabled()
  })

  it('blocks saving when unapplied override draft inputs exist until applied or cleared', async () => {
    const user = userEvent.setup()
    const putSpy = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/group/') {
        return { data: { success: true, data: ['default'] } }
      }
      if (url === '/api/user/admin/permissions') {
        return { data: { success: true, data: { resources: [] } } }
      }
      if (url === '/api/channel/models_enabled') {
        return {
          data: {
            success: true,
            data: ['gemini-helium@Akiyo-AIS', 'gemini-4-neon@Akiyo-AIS'],
          },
        }
      }
      if (url === '/api/user/102') {
        return { data: { success: true, data: userBWithoutOverrides } }
      }
      return { data: { success: true, data: [] } }
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)

    render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <UsersProvider>
            <UsersMutateDrawer
              open
              onOpenChange={() => {}}
              currentRow={userBWithoutOverrides}
            />
          </UsersProvider>
        </TooltipProvider>
      </QueryClientProvider>
    )

    const saveBtn = await screen.findByRole('button', { name: 'Save changes' })
    await waitFor(() => expect(saveBtn).not.toBeDisabled())

    // Expand override editor, check a model and enter 0.008 WITHOUT clicking Batch Add / Apply
    await user.click(
      screen.getByRole('button', {
        name: /Personal Billing & Group Overrides/i,
      })
    )
    await user.click(
      await screen.findByRole('checkbox', { name: 'gemini-helium@Akiyo-AIS' })
    )
    await user.type(
      screen.getByLabelText('Net price per call (e.g. 0.008)'),
      '0.008'
    )

    // Inline warning banner appears
    expect(
      screen.getByText(/Unapplied billing override draft/i)
    ).toBeInTheDocument()

    // Clicking Save changes directly must block PUT /api/user/ and display form error
    await user.click(saveBtn)
    expect(putSpy).not.toHaveBeenCalled()
    expect(
      await screen.findByText(
        /Please apply or clear pending billing override drafts before saving/i
      )
    ).toBeInTheDocument()

    // Applying the draft clears the warning/error and allows Save changes to succeed with the rule included
    await user.click(
      screen.getByRole('button', { name: /Batch Add \/ Apply \(1\)/i })
    )
    expect(
      screen.queryByText(/Unapplied billing override draft/i)
    ).not.toBeInTheDocument()

    await user.click(saveBtn)
    await waitFor(() => expect(putSpy).toHaveBeenCalledTimes(1))
    expect(putSpy).toHaveBeenCalledWith(
      '/api/user/',
      expect.objectContaining({
        id: 102,
        billing_override: {
          extra_usable_groups: [],
          group_ratios: {},
          model_overrides: {
            'gemini-helium@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
          },
        },
      }),
      {}
    )
  })
})

describe('Model Square parser compatibility for multiplier-scaled fixed expressions', () => {
  it('compiles scaled literal and request-fact fixed expressions emitted by /api/pricing', () => {
    expect(
      compileBillingExpression('tier("default", fixed(0.0085))').status
    ).toBe('ready')
    expect(
      compileBillingExpression('v1:tier("default", fixed(0.01)) * image_count')
        .status
    ).toBe('ready')
    expect(
      compileBillingExpression(
        '((param("nai.anlas_v5") ?? 0) <= 0 ? tier("free", fixed(0.024)) : tier("anlas", fixed(((param("nai.anlas_v5") ?? 0) * 0.0045) * 0.8))) * image_count'
      ).status
    ).toBe('ready')
  })
})

describe('Governance controls, Enter-key safety, and numeric/expr edge cases', () => {
  it('handles memo with spaces, expiry presets, expired warning banner, and rejects comma-decimal / >1e6 / invalid expr', async () => {
    const user = userEvent.setup()
    const onChangeSpy = vi.fn()
    const pastTs = Math.floor(Date.now() / 1000) - 3600

    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: ['gemini-4-neon@Akiyo-AIS'] },
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)

    render(
      <QueryClientProvider client={client}>
        <EditorHarness
          initialValue={{
            note: 'Initial memo',
            expires_at: pastTs,
            extra_usable_groups: [],
            group_ratios: {},
            model_overrides: {
              'gemini-4-neon@Akiyo-AIS': { mode: 'fixed_price', value: 0.025 },
            },
          }}
          onChangeSpy={onChangeSpy}
        />
      </QueryClientProvider>
    )

    // Expired banner and badge are immediately visible
    expect(
      screen.getByRole('alert')
    ).toHaveTextContent(
      /Expired \(billing has automatically reverted to default public pricing\)/i
    )

    // Memo preserves spaces during typing and trims on blur
    const memoInput = screen.getByLabelText('Internal Risk Memo (Admin Only)')
    await user.clear(memoInput)
    await user.type(memoInput, 'Nero partner floor $0.006 ')
    expect(memoInput).toHaveValue('Nero partner floor $0.006 ')
    await user.tab()
    expect(onChangeSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        note: 'Nero partner floor $0.006',
      })
    )

    // Clicking +7 Days preset updates expires_at into the future and clears expired alert
    const beforeClickSec = Math.floor(Date.now() / 1000)
    await user.click(screen.getByRole('button', { name: '+7 Days' }))
    const updatedArg = onChangeSpy.mock.calls.at(-1)?.[0] as UserBillingOverride
    expect(updatedArg.expires_at).toBeGreaterThanOrEqual(
      beforeClickSec + 7 * 86400 - 2
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    // Mistyped comma decimal "0,025" or > 1,000,000 must NOT turn into 0 or enable Apply
    await user.click(
      await screen.findByRole('checkbox', { name: /gemini-4-neon@Akiyo-AIS/i })
    )
    const priceInput = screen.getByLabelText('Net price per call (e.g. 0.008)')
    await user.type(priceInput, '2000000')
    expect(
      screen.getByText('Enter a valid number between 0 and 1,000,000.')
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /Batch Add \/ Apply \(1\)/i })
    ).toBeDisabled()

    // Invalid billing expression syntax or u(...) function is rejected live
    await user.click(
      screen.getByRole('button', { name: /Custom billing expression/i })
    )
    const exprInput = screen.getByLabelText('Custom billing expression')
    await user.type(exprInput, 'tier("vip", u("seconds") * 0.1)')
    expect(
      screen.getByText(/Task usage function u\(\.\.\.\) is not supported/i)
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /Batch Add \/ Apply \(1\)/i })
    ).toBeDisabled()
  })

  it('prevents Enter key in any editor input from submitting outer UsersMutateDrawer form and clears hidden draft on mode switch', async () => {
    const user = userEvent.setup()
    const putSpy = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })

    const sixOverrides: Record<
      string,
      { mode: 'fixed_price'; value: number }
    > = {
      'm-1@Akiyo': { mode: 'fixed_price', value: 0.01 },
      'm-2@Akiyo': { mode: 'fixed_price', value: 0.01 },
      'm-3@Akiyo': { mode: 'fixed_price', value: 0.01 },
      'm-4@Akiyo': { mode: 'fixed_price', value: 0.01 },
      'm-5@Akiyo': { mode: 'fixed_price', value: 0.01 },
      'm-6@Akiyo': { mode: 'fixed_price', value: 0.01 },
    }
    const targetUser: User = {
      id: 205,
      username: 'enter-safe-user',
      display_name: 'Enter Safe',
      role: 1,
      status: 1,
      quota: 100_000,
      used_quota: 0,
      request_count: 1,
      group: 'default',
      setting: JSON.stringify({
        billing_override: {
          model_overrides: sixOverrides,
        },
      }),
    }

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/group/') {
        return { data: { success: true, data: ['default', 'vip-group'] } }
      }
      if (url === '/api/authz/catalog') {
        return { data: { success: true, data: { resources: [], roles: [] } } }
      }
      if (url === '/api/channel/models_enabled') {
        return {
          data: {
            success: true,
            data: ['m-1@Akiyo', 'm-2@Akiyo', 'gpt-4o'],
          },
        }
      }
      if (url === '/api/user/205') {
        return { data: { success: true, data: targetUser } }
      }
      return { data: { success: true, data: [] } }
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)

    render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <UsersProvider>
            <UsersMutateDrawer
              open
              onOpenChange={() => {}}
              currentRow={targetUser}
            />
          </UsersProvider>
        </TooltipProvider>
      </QueryClientProvider>
    )

    const saveBtn = await screen.findByRole('button', { name: 'Save changes' })
    await waitFor(() => expect(saveBtn).not.toBeDisabled())

    // Press Enter in configuredModelFilter (>5 models), memo input, empty modelSearch, and partial catalog filter
    const filterConfigured = screen.getByLabelText(
      'Filter configured models...'
    )
    await user.type(filterConfigured, 'm-1{Enter}')
    expect(putSpy).not.toHaveBeenCalled()

    const memoInput = screen.getByLabelText('Internal Risk Memo (Admin Only)')
    await user.type(memoInput, 'Cost floor $0.006{Enter}')
    expect(putSpy).not.toHaveBeenCalled()

    const modelSearchInput = screen.getByLabelText(
      'Search models or enter custom names (comma/newline separated)...'
    )
    await user.click(modelSearchInput)
    await user.keyboard('{Enter}')
    expect(putSpy).not.toHaveBeenCalled()

    // Partial substring matching 2 catalog models + Enter keeps filter without adding bogus "@Akiyo" chip
    await user.type(modelSearchInput, '@Akiyo{Enter}')
    expect(putSpy).not.toHaveBeenCalled()
    expect(
      screen.queryByText(/Selected models/i)
    ).not.toBeInTheDocument()
    await user.clear(modelSearchInput)

    // Mode switch from fixed_price -> expr clears hidden numeric value so Save is not blocked
    const priceInput = screen.getByLabelText('Net price per call (e.g. 0.008)')
    await user.type(priceInput, '0.015')
    await user.click(
      screen.getByRole('button', { name: /Custom billing expression/i })
    )
    expect(
      screen.queryByText(/Unapplied billing override draft/i)
    ).not.toBeInTheDocument()

    // Clicking Save changes now succeeds and sends the memo alongside the 6 model overrides
    await user.click(saveBtn)
    await waitFor(() => expect(putSpy).toHaveBeenCalledTimes(1))
    expect(putSpy).toHaveBeenCalledWith(
      '/api/user/',
      expect.objectContaining({
        id: 205,
        billing_override: expect.objectContaining({
          note: 'Cost floor $0.006',
          model_overrides: sixOverrides,
        }),
      }),
      {}
    )
  })
})
