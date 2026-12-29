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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { Users } from '@/features/users'
import { api } from '@/lib/api'
import { Route as UsersRoute } from '@/routes/_authenticated/users/index'
import { useAuthStore } from '@/stores/auth-store'

import type { SpecialPricingOverviewData, User } from '../../types'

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

const sampleOverviewData: SpecialPricingOverviewData = {
  generated_at: 1798516800,
  summary: {
    total_special_users: 3,
    personal_override_users: 2,
    special_group_users: 2,
    free_zero_users: 1,
    deep_discount_users: 1,
    expired_or_expiring_users: 1,
    total_used_quota: 25_000_000,
  },
  items: [
    {
      user_id: 11,
      username: 'free-tester',
      display_name: 'Free Tester',
      status: 1,
      group: 'ArNOOOO',
      is_special_user_group: true,
      user_group_base_ratio: 0,
      user_group_has_ratio: true,
      quota: 10_000_000,
      used_quota: 15_000_000,
      request_count: 850,
      remark: 'Internal QA account',
      override_note: '',
      expires_at: 0,
      is_expired: false,
      is_expiring_soon: false,
      risk_flags: ['free_zero'],
      group_rules: [
        {
          source: 'user_group',
          target_group: 'ArNOOOO',
          public_ratio: 1,
          public_ratio_configured: true,
          effective_ratio: 0,
          discount_ratio: 0,
          risk_flags: ['free_zero'],
        },
      ],
      extra_groups: [
        {
          source: 'group_special_usable',
          group: 'restricted-pool',
          action: 'remove',
        },
      ],
      model_rules: [],
    },
    {
      user_id: 42,
      username: 'nero',
      display_name: 'Nero Partner',
      status: 1,
      group: 'vip-partner',
      is_special_user_group: true,
      user_group_base_ratio: 0.8,
      user_group_has_ratio: true,
      quota: 50_000_000,
      used_quota: 9_000_000,
      request_count: 320,
      remark: 'Partner contract',
      override_note: 'Nero downstream floor $0.006',
      expires_at: 1893456000,
      is_expired: false,
      is_expiring_soon: false,
      risk_flags: ['deep_discount'],
      group_rules: [
        {
          source: 'personal_override',
          target_group: 'Akiyo自营AIStudio-按量',
          public_ratio: 0.3,
          public_ratio_configured: true,
          effective_ratio: 0.12,
          discount_ratio: 0.4,
          risk_flags: ['deep_discount'],
        },
      ],
      extra_groups: [
        {
          source: 'personal_override',
          group: 'hidden-ais-pool',
          action: 'add',
        },
      ],
      model_rules: [
        {
          model_name: 'gemini-4-neon@Akiyo-AIS',
          mode: 'fixed_price',
          value: 0.008,
          ignore_group_ratio: true,
          public_summary: '$0.03 / call',
          public_fixed_price: 0.03,
          effective_summary: '$0.008 / call',
          discount_ratio: 0.266667,
          risk_flags: ['deep_discount'],
        },
      ],
    },
    {
      user_id: 77,
      username: 'contest-expired',
      display_name: 'Contest User',
      status: 1,
      group: 'default',
      is_special_user_group: false,
      user_group_base_ratio: 1,
      user_group_has_ratio: true,
      quota: 1_000_000,
      used_quota: 1_000_000,
      request_count: 40,
      remark: '',
      override_note: 'Weekend hackathon promo',
      expires_at: 1700000000,
      is_expired: true,
      is_expiring_soon: false,
      risk_flags: ['expired'],
      group_rules: [],
      extra_groups: [],
      model_rules: [
        {
          model_name: 'gemini-2.5-flash',
          mode: 'multiplier',
          value: 0.5,
          public_summary: 'ratio 1x',
          effective_summary: '0.5x',
          discount_ratio: 0.5,
          risk_flags: ['expired'],
        },
      ],
    },
  ],
}

async function renderUsersPage(initialEntry = '/users/') {
  const root = createRootRoute()
  const auth = createRoute({
    getParentRoute: () => root,
    id: '_authenticated',
  })
  const usersRoute = createRoute({
    getParentRoute: () => auth,
    path: 'users/',
    validateSearch: UsersRoute.options.validateSearch,
    component: () => (
      <TooltipProvider>
        <Users />
      </TooltipProvider>
    ),
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([usersRoute])]),
    history: createMemoryHistory({ initialEntries: [initialEntry] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  await router.load()

  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )

  return { router, client, ...view }
}

describe('SpecialPricingOverview & /users unified risk ledger', () => {
  it('switches between All Users and Special Pricing Overview, renders risk cards/chips, and filters via cards, pills, and instant search', async () => {
    const user = userEvent.setup()

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/user/special_pricing_overview') {
        return { data: { success: true, data: sampleOverviewData } }
      }
      if (url === '/api/group/') {
        return { data: { success: true, data: ['default', 'ArNOOOO'] } }
      }
      if (url === '/api/user/') {
        return {
          data: {
            success: true,
            data: { items: [], total: 0, page: 1, page_size: 20 },
          },
        }
      }
      return { data: { success: true, data: [] } }
    })

    const { router } = await renderUsersPage('/users/')

    // Live tab badge displays total_special_users (3)
    const overviewTab = await screen.findByRole('tab', {
      name: /Special Pricing & Group Overview/i,
    })
    await waitFor(() => expect(within(overviewTab).getByText('3')).toBeVisible())

    // Switch to Special Pricing & Group Overview tab and verify URL view param updates
    await user.click(overviewTab)
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({
        view: 'special_pricing',
      })
    )

    // Verify all 3 ledger rows and their inline rules/badges render without hovering
    const freeRow = await screen.findByTestId('special-pricing-row-11')
    expect(within(freeRow).getByText(/Free \/ 0x Ratio/i)).toBeInTheDocument()
    expect(
      within(freeRow).getByText(/User Group ArNOOOO: 0x/i)
    ).toBeInTheDocument()
    expect(within(freeRow).getByText(/- restricted-pool/i)).toBeInTheDocument()

    const neroRow = screen.getByTestId('special-pricing-row-42')
    expect(
      within(neroRow).getByText('Nero downstream floor $0.006')
    ).toBeInTheDocument()
    expect(
      within(neroRow).getByText(/gemini-4-neon@Akiyo-AIS:/i)
    ).toBeInTheDocument()
    expect(
      within(neroRow).getByText(/\+ hidden-ais-pool/i)
    ).toBeInTheDocument()

    const expiredRow = screen.getByTestId('special-pricing-row-77')
    expect(
      within(expiredRow).getByText(/Expired · Auto-reverted to Public Price/i)
    ).toBeInTheDocument()

    // Click "Zero / Free High-Risk" stat card -> filters down to user #11 only
    await user.click(
      screen.getByRole('button', { name: /Zero \/ Free High-Risk/i })
    )
    expect(screen.getByTestId('special-pricing-row-11')).toBeInTheDocument()
    expect(
      screen.queryByTestId('special-pricing-row-42')
    ).not.toBeInTheDocument()
    expect(
      screen.queryByTestId('special-pricing-row-77')
    ).not.toBeInTheDocument()

    // Click "Due / Expired" pill -> shows user #77 only
    await user.click(screen.getByRole('button', { name: 'Due / Expired' }))
    expect(screen.getByTestId('special-pricing-row-77')).toBeInTheDocument()
    expect(
      screen.queryByTestId('special-pricing-row-11')
    ).not.toBeInTheDocument()

    // Reset to "All" and test instant client-side search across model name & memo & #ID
    await user.click(screen.getByRole('button', { name: 'All' }))
    const searchInput = screen.getByLabelText(
      'Search user, #ID, group, model, or risk memo...'
    )

    await user.type(searchInput, 'gemini-4-neon')
    expect(screen.getByTestId('special-pricing-row-42')).toBeInTheDocument()
    expect(
      screen.queryByTestId('special-pricing-row-11')
    ).not.toBeInTheDocument()

    await user.clear(searchInput)
    await user.type(searchInput, 'hackathon')
    expect(screen.getByTestId('special-pricing-row-77')).toBeInTheDocument()
    expect(
      screen.queryByTestId('special-pricing-row-42')
    ).not.toBeInTheDocument()

    await user.clear(searchInput)
    await user.type(searchInput, '#11')
    expect(screen.getByTestId('special-pricing-row-11')).toBeInTheDocument()
  })

  it('executes 1-click Clear Personal Overrides and Reset to Default Group while preserving rpm_limit, role, and untouched settings', async () => {
    const user = userEvent.setup()

    const fullNeroUser: User = {
      id: 42,
      username: 'nero',
      display_name: 'Nero Partner',
      role: 10,
      status: 1,
      quota: 50_000_000,
      used_quota: 9_000_000,
      request_count: 320,
      group: 'vip-partner',
      remark: 'Partner contract',
      email: 'nero@example.com',
      setting: JSON.stringify({
        rpm_limit: 180,
        billing_override: {
          note: 'Nero downstream floor $0.006',
          expires_at: 1893456000,
          extra_usable_groups: ['hidden-ais-pool'],
          group_ratios: { 'Akiyo自营AIStudio-按量': 0.12 },
          model_overrides: {
            'gemini-4-neon@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
          },
        },
      }),
      admin_permissions: {
        user: { read: true, write: false },
      },
    }

    let overviewFetchCount = 0
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/user/special_pricing_overview') {
        overviewFetchCount += 1
        return { data: { success: true, data: sampleOverviewData } }
      }
      if (url === '/api/user/42') {
        return { data: { success: true, data: fullNeroUser } }
      }
      if (url === '/api/group/') {
        return { data: { success: true, data: ['default', 'vip-partner'] } }
      }
      if (url === '/api/authz/catalog') {
        return { data: { success: true, data: { resources: [], roles: [] } } }
      }
      return { data: { success: true, data: [] } }
    })

    const putSpy = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })

    await renderUsersPage('/users/?view=special_pricing')

    const neroRow = await screen.findByTestId('special-pricing-row-42')

    // 1. Test 1-click "Clear Personal Overrides": preserves group ('vip-partner'), rpm_limit (180), remark, and omits admin_permissions
    await user.click(
      within(neroRow).getByRole('button', { name: 'Clear Personal Overrides' })
    )
    const dialog = await screen.findByRole('alertdialog')
    await user.click(
      within(dialog).getByRole('button', { name: 'Clear Personal Overrides' })
    )

    await waitFor(() => expect(putSpy).toHaveBeenCalledTimes(1))
    expect(putSpy).toHaveBeenLastCalledWith(
      '/api/user/',
      {
        id: 42,
        username: 'nero',
        display_name: 'Nero Partner',
        password: undefined,
        group: 'vip-partner',
        remark: 'Partner contract',
        rpm_limit: 180,
        billing_override: {
          extra_usable_groups: [],
          group_ratios: {},
          model_overrides: {},
        },
      },
      {}
    )
    await waitFor(() => expect(overviewFetchCount).toBeGreaterThanOrEqual(2))

    // 2. Test 1-click "Reset to Default Group": sets group='default' while preserving rpm_limit (180) and full billing_override (including note & expires_at)!
    await user.click(
      within(neroRow).getByRole('button', { name: 'Reset to Default Group' })
    )
    const resetDialog = await screen.findByRole('alertdialog')
    await user.click(
      within(resetDialog).getByRole('button', {
        name: 'Reset to Default Group',
      })
    )

    await waitFor(() => expect(putSpy).toHaveBeenCalledTimes(2))
    expect(putSpy).toHaveBeenLastCalledWith(
      '/api/user/',
      {
        id: 42,
        username: 'nero',
        display_name: 'Nero Partner',
        password: undefined,
        group: 'default',
        remark: 'Partner contract',
        rpm_limit: 180,
        billing_override: {
          note: 'Nero downstream floor $0.006',
          expires_at: 1893456000,
          extra_usable_groups: ['hidden-ais-pool'],
          group_ratios: { 'Akiyo自营AIStudio-按量': 0.12 },
          model_overrides: {
            'gemini-4-neon@Akiyo-AIS': { mode: 'fixed_price', value: 0.008 },
          },
        },
      },
      {}
    )

    // 3. Test "Edit Config" opens UsersMutateDrawer with loaded user bindings (nero@example.com)
    await user.click(
      within(neroRow).getByRole('button', { name: 'Edit Config' })
    )
    expect(
      await screen.findByDisplayValue('nero@example.com')
    ).toBeInTheDocument()
  })
})
