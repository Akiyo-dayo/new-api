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
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { useState } from 'react'
import { beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { RPMLimitSection } from '../rpm-limit-section'
import { isValidRPMGroupJSON } from '../rpm-limits'

const GATEWAY = 'Akiyo自有反重力-网关'

function Fixture(props: { groups: string }) {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <RPMLimitSection
          defaultValues={{
            ModelRequestRPMDefault: 0,
            ModelRequestRPMGroup: props.groups,
          }}
        />
      </SettingsPageProvider>
    </>
  )
}

function renderSection(groups: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const router = createRouter({
    routeTree: createRootRoute({
      component: () => <Fixture groups={groups} />,
    }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: ['default', GATEWAY] },
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

test('a stored group RPM is listed with its per-user limit', async () => {
  renderSection(JSON.stringify({ [GATEWAY]: 10, free: 0 }))

  const gatewayRow = (await screen.findByText(GATEWAY)).closest('tr')
  expect(gatewayRow).not.toBeNull()
  expect(within(gatewayRow as HTMLElement).getByText('10')).toBeInTheDocument()
  const freeRow = screen.getByText('free').closest('tr')
  expect(
    within(freeRow as HTMLElement).getByText('Unlimited')
  ).toBeInTheDocument()
})

test('changing the default RPM saves only that option', async () => {
  renderSection('{}')
  const input = await screen.findByRole('spinbutton', { name: 'Default RPM' })

  fireEvent.change(input, { target: { value: '60' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save RPM limits' }))

  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith('/api/option/', {
      key: 'ModelRequestRPMDefault',
      value: 60,
    })
  )
  expect(api.put).toHaveBeenCalledTimes(1)
})

test('a negative default RPM shows a field error and is not saved', async () => {
  renderSection('{}')
  const input = await screen.findByRole('spinbutton', { name: 'Default RPM' })

  fireEvent.change(input, { target: { value: '-1' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save RPM limits' }))

  await waitFor(() => expect(input).toHaveAttribute('aria-invalid', 'true'))
  expect(api.put).not.toHaveBeenCalled()
})

test('deleting a group RPM saves the map without it', async () => {
  renderSection(JSON.stringify({ [GATEWAY]: 10, free: 0 }))
  const freeRow = (await screen.findByText('free')).closest('tr') as HTMLElement

  fireEvent.click(within(freeRow).getByRole('button', { name: 'Open menu' }))
  fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
  fireEvent.click(screen.getByRole('button', { name: 'Save RPM limits' }))

  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const call = vi.mocked(api.put).mock.calls[0]
  expect(call[0]).toBe('/api/option/')
  const body = call[1] as { key: string; value: string }
  expect(body.key).toBe('ModelRequestRPMGroup')
  expect(JSON.parse(body.value)).toEqual({ [GATEWAY]: 10 })
})

test('a group picked from the dropdown is added with its RPM and saved', async () => {
  renderSection('{}')
  fireEvent.click(await screen.findByRole('button', { name: 'Add group RPM' }))
  const dialog = await screen.findByRole('dialog')

  fireEvent.click(within(dialog).getByRole('button', { name: 'Group Name' }))
  fireEvent.click(await screen.findByRole('option', { name: GATEWAY }))
  fireEvent.change(within(dialog).getByLabelText('RPM per user'), {
    target: { value: '10' },
  })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add' }))
  fireEvent.click(screen.getByRole('button', { name: 'Save RPM limits' }))

  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const body = vi.mocked(api.put).mock.calls[0][1] as {
    key: string
    value: string
  }
  expect(body.key).toBe('ModelRequestRPMGroup')
  expect(JSON.parse(body.value)).toEqual({ [GATEWAY]: 10 })
})

test.each([
  ['{"a": 10, "b": 0}', true],
  ['', true],
  ['{"a": -1}', false],
  ['{"a": 1.5}', false],
  ['{"a": 1000001}', false],
  ['{"a": [10, 5]}', false],
  ['[10]', false],
])('group RPM JSON %s is valid=%s', (value, valid) => {
  expect(isValidRPMGroupJSON(value)).toBe(valid)
})
