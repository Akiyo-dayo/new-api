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
import { describe, expect, it } from 'vitest'

import { buildQueryParams as buildDashboardQueryParams } from '@/features/dashboard/lib/filters'
import { buildApiParams } from '@/features/usage-logs/lib/utils'

describe('exclude_self query parameter wiring', () => {
  it('attaches exclude_self for admin common logs and omits it for non-admin views', () => {
    const adminExcluded = buildApiParams({
      page: 1,
      pageSize: 20,
      searchParams: {},
      isAdmin: true,
      excludeSelf: true,
    })
    expect(adminExcluded.exclude_self).toBe(true)

    const adminIncluded = buildApiParams({
      page: 1,
      pageSize: 20,
      searchParams: {},
      isAdmin: true,
      excludeSelf: false,
    })
    expect(adminIncluded.exclude_self).toBe(false)

    const selfScope = buildApiParams({
      page: 1,
      pageSize: 20,
      searchParams: {},
      isAdmin: false,
      excludeSelf: true,
    })
    expect(selfScope.exclude_self).toBeUndefined()
  })

  it('forwards exclude_self in dashboard query params when defined', () => {
    const range = { start_timestamp: 1000, end_timestamp: 2000 }
    expect(
      buildDashboardQueryParams(range, { exclude_self: true }).exclude_self
    ).toBe(true)
    expect(
      buildDashboardQueryParams(range, { exclude_self: false }).exclude_self
    ).toBe(false)
    expect(buildDashboardQueryParams(range, {}).exclude_self).toBeUndefined()
  })
})
