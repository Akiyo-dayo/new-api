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
import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { StaticRowActions } from '@/components/data-table/static/static-row-actions'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getGroups } from '@/features/users/api'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  MAX_RPM,
  parseRPMGroups,
  serializeRPMGroups,
  type RPMGroupEntry,
} from './rpm-limits'

type RPMGroupEditorProps = {
  value: string
  onChange: (value: string) => void
}

/**
 * Edits the group → RPM map. The windowed limit editor next to it stores
 * [total, success] pairs per group, so its table and dialog cannot hold a single RPM.
 */
export function RPMGroupEditor(props: RPMGroupEditorProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const entries = useMemo(() => parseRPMGroups(props.value), [props.value])
  const [editing, setEditing] = useState<RPMGroupEntry | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [draftGroup, setDraftGroup] = useState('')
  const [draftRPM, setDraftRPM] = useState('')

  const { data: groupsData } = useQuery({
    queryKey: ['groups'],
    queryFn: async () => requireServerSuccess(await getGroups()),
    staleTime: 5 * 60 * 1000,
  })
  const groupOptions = (groupsData?.data ?? []).map((group) => ({
    value: group,
    label: group,
  }))

  const parsedRPM = Number(draftRPM)
  const rpmValid =
    draftRPM.trim() !== '' &&
    Number.isInteger(parsedRPM) &&
    parsedRPM >= 0 &&
    parsedRPM <= MAX_RPM
  const draftValid = draftGroup.trim() !== '' && rpmValid

  const openDialog = (entry: RPMGroupEntry | null) => {
    setEditing(entry)
    setDraftGroup(entry?.group ?? '')
    setDraftRPM(entry ? String(entry.rpm) : '')
    setDialogOpen(true)
  }

  const save = () => {
    if (!draftValid) return
    const group = draftGroup.trim()
    const next = entries.filter(
      (entry) => entry.group !== group && entry.group !== editing?.group
    )
    next.push({ group, rpm: parsedRPM })
    props.onChange(serializeRPMGroups(next))
    setDialogOpen(false)
  }

  const remove = (group: string) => {
    props.onChange(
      serializeRPMGroups(entries.filter((entry) => entry.group !== group))
    )
  }

  return (
    <div className='space-y-4'>
      <div className='flex justify-end'>
        <Button type='button' onClick={() => openDialog(null)}>
          <Plus className='mr-2 h-4 w-4' aria-hidden='true' />
          {t('Add group RPM')}
        </Button>
      </div>

      <StaticDataTable
        data={entries}
        getRowKey={(entry) => entry.group}
        emptyContent={t('No group RPM limits configured.')}
        columns={[
          {
            id: 'group',
            header: t('Group Name'),
            cellClassName: 'font-medium',
            cell: (entry) => entry.group,
          },
          {
            id: 'rpm',
            header: t('RPM per user'),
            className: 'text-right',
            cellClassName: 'text-right font-mono',
            cell: (entry) =>
              entry.rpm === 0
                ? t('Unlimited')
                : formatNumber(entry.rpm, locale),
          },
          {
            id: 'actions',
            header: t('Actions'),
            className: 'text-right',
            cellClassName: 'text-right',
            cell: (entry) => (
              <StaticRowActions
                editLabel={t('Edit')}
                deleteLabel={t('Delete')}
                menuLabel={t('Open menu')}
                onEdit={() => openDialog(entry)}
                onDelete={() => remove(entry.group)}
              />
            ),
          },
        ]}
      />

      <Dialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        title={editing ? t('Edit group RPM') : t('Add group RPM')}
        contentClassName='sm:max-w-[460px]'
        contentHeight='auto'
        bodyClassName='space-y-4'
        footer={
          <>
            <Button
              type='button'
              variant='outline'
              onClick={() => setDialogOpen(false)}
            >
              {t('Cancel')}
            </Button>
            <Button type='button' onClick={save} disabled={!draftValid}>
              {editing ? t('Update') : t('Add')}
            </Button>
          </>
        }
      >
        <div className='space-y-2'>
          <Label htmlFor='rpm-group-name'>{t('Group Name')}</Label>
          <Combobox
            id='rpm-group-name'
            aria-label={t('Group Name')}
            options={groupOptions}
            value={draftGroup}
            onValueChange={(value) => setDraftGroup(value ?? '')}
            allowCustomValue
            className='w-full'
            placeholder={t('Select a group')}
          />
        </div>
        <div className='space-y-2'>
          <Label htmlFor='rpm-group-value'>{t('RPM per user')}</Label>
          <Input
            id='rpm-group-value'
            type='number'
            min={0}
            max={MAX_RPM}
            step={1}
            value={draftRPM}
            onChange={(e) => setDraftRPM(e.target.value)}
            aria-invalid={draftRPM !== '' && !rpmValid}
          />
          <p className='text-muted-foreground text-xs'>
            {t(
              'Requests each user may send per minute in this group. 0 = unlimited.'
            )}
          </p>
        </div>
      </Dialog>
    </div>
  )
}
