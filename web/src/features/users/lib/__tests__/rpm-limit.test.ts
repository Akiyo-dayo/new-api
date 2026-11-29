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
import { expect, test } from 'vitest'

import type { User } from '../../types'
import {
  USER_FORM_DEFAULT_VALUES,
  transformFormDataToPayload,
  transformUserToFormDefaults,
  userFormSchema,
} from '../user-form'

const baseUser: User = {
  id: 7,
  username: 'alice',
  display_name: 'alice',
  quota: 0,
  used_quota: 0,
  request_count: 0,
  group: 'default',
  status: 1,
  role: 1,
}

test.each([
  ['{"rpm_limit":10,"language":"zh"}', '10'],
  ['{"rpm_limit":0}', '0'],
  ['{"language":"zh"}', ''],
  ['', ''],
  ['not json', ''],
])('user setting %s loads the RPM field as "%s"', (setting, expected) => {
  expect(transformUserToFormDefaults({ ...baseUser, setting }).rpm_limit).toBe(
    expected
  )
})

test.each([
  ['10', 10],
  ['0', 0],
  ['', -1],
])('saving RPM field "%s" sends rpm_limit %d', (rpm, expected) => {
  const payload = transformFormDataToPayload(
    { ...USER_FORM_DEFAULT_VALUES, username: 'alice', rpm_limit: rpm },
    7
  )
  expect(payload.rpm_limit).toBe(expected)
})

test('creating a user does not send rpm_limit', () => {
  const payload = transformFormDataToPayload({
    ...USER_FORM_DEFAULT_VALUES,
    username: 'alice',
    rpm_limit: '10',
  })
  expect(payload.rpm_limit).toBeUndefined()
})

test.each(['-1', '1.5', 'abc', '1000001'])(
  'RPM field "%s" fails validation',
  (rpm) => {
    const result = userFormSchema.safeParse({
      ...USER_FORM_DEFAULT_VALUES,
      username: 'alice',
      rpm_limit: rpm,
    })
    expect(result.success).toBe(false)
  }
)
