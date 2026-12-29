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
import { getRouteApi } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import {
  SpecialPricingOverview,
  useSpecialPricingOverviewQuery,
} from './components/special-pricing-overview'
import { UsersDeleteDialog } from './components/users-delete-dialog'
import { UsersMutateDrawer } from './components/users-mutate-drawer'
import { UsersPrimaryButtons } from './components/users-primary-buttons'
import { UsersProvider, useUsers } from './components/users-provider'
import { UsersTable } from './components/users-table'

const route = getRouteApi('/_authenticated/users/')

function UsersContent() {
  const { t } = useTranslation()
  const { open, setOpen, currentRow } = useUsers()
  const routeSearch = route.useSearch()
  const routeNavigate = route.useNavigate()
  const { data: overviewData } = useSpecialPricingOverviewQuery()

  const activeView =
    routeSearch.view === 'special_pricing' ? 'special_pricing' : 'all'

  const handleViewChange = (nextValue: unknown) => {
    const nextView =
      nextValue === 'special_pricing' ? 'special_pricing' : 'all'
    routeNavigate({
      search: (prev) => ({
        ...prev,
        view: nextView === 'special_pricing' ? 'special_pricing' : undefined,
      }),
    })
  }

  const summary = overviewData?.summary
  let tabBadgeVariant: 'destructive' | 'warning' | 'secondary' = 'secondary'
  if (summary !== undefined) {
    if (summary.free_zero_users > 0) {
      tabBadgeVariant = 'destructive'
    } else if (summary.deep_discount_users > 0) {
      tabBadgeVariant = 'warning'
    }
  }

  return (
    <>
      <SectionPageLayout fixedContent={activeView === 'all'}>
        <SectionPageLayout.Title>{t('Users')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <UsersPrimaryButtons />
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <Tabs
            value={activeView}
            onValueChange={handleViewChange}
            className='flex h-full min-h-0 flex-col gap-3'
          >
            <div className='shrink-0 border-b'>
              <TabsList
                variant='line'
                className='justify-start gap-4 group-data-horizontal/tabs:h-9'
              >
                <TabsTrigger value='all'>{t('All Users')}</TabsTrigger>
                <TabsTrigger value='special_pricing' className='gap-1.5'>
                  <span>{t('Special Pricing & Group Overview')}</span>
                  {summary !== undefined && (
                    <Badge
                      variant={tabBadgeVariant}
                      className='h-5 px-1.5 py-0 text-[11px] tabular-nums'
                    >
                      {summary.total_special_users}
                    </Badge>
                  )}
                </TabsTrigger>
              </TabsList>
            </div>

            <TabsContent value='all' className='min-h-0 flex-1'>
              <div className='flex h-full min-h-0 flex-col'>
                <UsersTable />
              </div>
            </TabsContent>

            <TabsContent
              value='special_pricing'
              className='min-h-0 flex-1 overflow-y-auto pr-0.5'
            >
              <SpecialPricingOverview />
            </TabsContent>
          </Tabs>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <UsersMutateDrawer
        open={open === 'create' || open === 'update'}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        currentRow={open === 'update' ? currentRow || undefined : undefined}
      />
      <UsersDeleteDialog />
    </>
  )
}

export function Users() {
  return (
    <UsersProvider>
      <UsersContent />
    </UsersProvider>
  )
}
