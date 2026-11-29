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
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import { RPMGroupEditor } from './rpm-group-editor'
import { MAX_RPM, isValidRPMGroupJSON } from './rpm-limits'

const createRPMLimitSchema = (t: (key: string) => string) =>
  z.object({
    ModelRequestRPMDefault: z
      .number({ error: t('Enter a whole number') })
      .int(t('Enter a whole number'))
      .min(0, t('Must be ≥ 0'))
      .max(MAX_RPM, t('Must be ≤ 1,000,000')),
    ModelRequestRPMGroup: z.string().refine(isValidRPMGroupJSON, {
      message: t('Invalid JSON format or values out of allowed range'),
    }),
  })

type RPMLimitFormValues = z.infer<ReturnType<typeof createRPMLimitSchema>>

type RPMLimitSectionProps = {
  defaultValues: RPMLimitFormValues
}

export function RPMLimitSection(props: RPMLimitSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()

  const form = useForm<RPMLimitFormValues>({
    resolver: zodResolver(createRPMLimitSchema(t)),
    mode: 'onChange',
    defaultValues: props.defaultValues,
  })

  useEffect(() => {
    form.reset(props.defaultValues)
  }, [props.defaultValues, form])

  const onSubmit = async (values: RPMLimitFormValues) => {
    if (
      values.ModelRequestRPMDefault !==
      props.defaultValues.ModelRequestRPMDefault
    ) {
      await updateOption.mutateAsync({
        key: 'ModelRequestRPMDefault',
        value: values.ModelRequestRPMDefault,
      })
    }
    if (
      values.ModelRequestRPMGroup !== props.defaultValues.ModelRequestRPMGroup
    ) {
      await updateOption.mutateAsync({
        key: 'ModelRequestRPMGroup',
        value:
          values.ModelRequestRPMGroup.trim() === ''
            ? '{}'
            : values.ModelRequestRPMGroup,
      })
    }
  }

  return (
    <SettingsSection title={t('RPM Limits')}>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Requests per minute for each user. A per-user value set on the user page overrides the group value, and the group value overrides the default. 0 = unlimited. Works independently of the windowed rate limit switch.'
        )}
      </p>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save RPM limits'
          />
          <FormField
            control={form.control}
            name='ModelRequestRPMDefault'
            render={({ field }) => (
              <FormItem className='max-w-xs'>
                <FormLabel>{t('Default RPM')}</FormLabel>
                <FormControl>
                  <Input
                    type='number'
                    min={0}
                    max={MAX_RPM}
                    step={1}
                    {...field}
                    onChange={(e) => field.onChange(e.target.valueAsNumber)}
                  />
                </FormControl>
                <FormDescription>
                  {t('Applies to groups without their own RPM. 0 = unlimited.')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='ModelRequestRPMGroup'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Group RPM')}</FormLabel>
                <FormControl>
                  <RPMGroupEditor
                    value={field.value}
                    onChange={field.onChange}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    "The group is the token's group; tokens on auto or a ratio range use the user's own group. Each user is counted separately."
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
