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
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { getPricing } from '@/features/pricing/api'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { useAuthStore } from '@/stores/auth-store'

import { StudioControls } from './components/studio-controls'
import { StudioError, StudioGallery } from './components/studio-gallery'
import {
  buildStudioCatalog,
  estimateStudioCost,
  groupRatioOf,
  type StudioEstimate,
} from './lib/catalog'
import {
  deleteStudioRecordAssets,
  loadStudioForm,
  loadStudioHistory,
  prependStudioRecord,
  saveStudioForm,
  saveStudioHistory,
  storeStudioImages,
  type StudioRecord,
} from './lib/history'
import {
  buildStudioRequest,
  extractStudioImages,
  sendStudioRequest,
  StudioRequestError,
  type StudioForm,
  type StudioInputs,
} from './lib/requests'
import { restoreStudioForm, validateStudioForm } from './lib/validate'

function formatUSD(usd: number) {
  return formatBillingCurrencyFromUSD(usd, {
    digitsLarge: 4,
    digitsSmall: 6,
    abbreviate: false,
  })
}

function EstimateLine(props: { estimate: StudioEstimate | null }) {
  const { t } = useTranslation()
  const { estimate } = props
  if (!estimate) return null
  if (estimate.status === 'usage') {
    return (
      <p className='text-muted-foreground text-sm'>
        {t('Billed by usage; no estimate before the call.')}
      </p>
    )
  }
  if (estimate.status === 'unknown') {
    return (
      <p className='text-muted-foreground text-sm'>
        {t('The price of this request is unavailable.')}
      </p>
    )
  }
  return (
    <div className='space-y-1'>
      <p className='text-sm'>
        <span className='text-muted-foreground'>{t('Estimated price')}: </span>
        <span className='font-medium'>{formatUSD(estimate.usd)}</span>
        {estimate.anlas !== undefined && (
          <span className='text-muted-foreground'>
            {' · '}
            {estimate.anlas > 0
              ? t('{{count}} Anlas per image', { count: estimate.anlas })
              : t('No Anlas')}
          </span>
        )}
      </p>
      {estimate.anlas !== undefined && estimate.anlas > 0 && (
        <p className='text-xs text-amber-600 dark:text-amber-400'>
          {t(
            'This request costs Anlas (over 1 MP, more than 28 steps, or reference images) and is priced per Anlas. NovelAI refuses it while the account pool has no Anlas left; stay within 1 MP and 28 steps without references for the regular price.'
          )}
        </p>
      )}
    </div>
  )
}

export function ImageStudio() {
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  if (userId == null) {
    return (
      <p role='status' className='text-muted-foreground p-6 text-sm'>
        {t('Loading...')}
      </p>
    )
  }
  return <ImageStudioWorkspace key={userId} userId={userId} />
}

function ImageStudioWorkspace(props: { userId: number }) {
  const { t } = useTranslation()
  const { userId } = props
  const pricing = useQuery({
    queryKey: ['image-studio-pricing'],
    queryFn: getPricing,
    staleTime: 60_000,
  })
  const catalog = useMemo(
    () => buildStudioCatalog(pricing.data),
    [pricing.data]
  )
  const [form, setForm] = useState<StudioForm>(() =>
    restoreStudioForm(loadStudioForm(userId))
  )
  const [inputs, setInputs] = useState<StudioInputs>({ characterRefs: [] })
  const [history, setHistory] = useState<StudioRecord[]>(() =>
    loadStudioHistory(userId)
  )
  const [latestId, setLatestId] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Error | null>(null)
  const abort = useRef<AbortController | null>(null)
  const historyRef = useRef(history)
  historyRef.current = history

  const model = catalog.find((item) => item.name === form.model) ?? catalog[0]
  const group =
    model && model.groups.includes(form.group) ? form.group : model?.groups[0]

  useEffect(() => {
    if (!model || !group) return
    if (form.model === model.name && form.group === group) return
    setForm((current) => ({ ...current, model: model.name, group }))
  }, [model, group, form.model, form.group])
  useEffect(() => saveStudioForm(userId, form), [userId, form])
  useEffect(() => saveStudioHistory(userId, history), [userId, history])
  useEffect(() => () => abort.current?.abort(), [])

  const effectiveForm: StudioForm = {
    ...form,
    model: model?.name ?? '',
    group: group ?? '',
  }
  const problem = model
    ? validateStudioForm(model.kind, effectiveForm, inputs)
    : 'Select a model'
  const request = model
    ? buildStudioRequest(model.kind, effectiveForm, inputs)
    : null
  const estimate =
    model && request
      ? estimateStudioCost(
          model,
          groupRatioOf(pricing.data, effectiveForm.group),
          request.billingBody,
          request.imageCount
        )
      : null

  const updateForm = (patch: Partial<StudioForm>) => {
    setForm((current) => ({ ...current, ...patch }))
    if (patch.model !== undefined && patch.model !== form.model) {
      // Inputs belong to one provider's request shape.
      setInputs({ characterRefs: [] })
    }
  }

  const generate = async () => {
    if (!model || !request || problem || busy) return
    const controller = new AbortController()
    abort.current = controller
    setBusy(true)
    setError(null)
    const started = Date.now()
    try {
      const json = await sendStudioRequest(request, controller.signal)
      const { images, text } = extractStudioImages(model.kind, json)
      if (images.length === 0) {
        throw new StudioRequestError(
          200,
          JSON.stringify(json).slice(0, 8000),
          text
            ? `${t('The provider returned no images')}: ${text}`
            : t('The provider returned no images')
        )
      }
      const stored = await storeStudioImages(images)
      const settings: Partial<StudioForm> = { ...effectiveForm }
      const record: StudioRecord = {
        id: crypto.randomUUID(),
        createdAt: Date.now(),
        kind: model.kind,
        model: model.name,
        group: effectiveForm.group,
        prompt: effectiveForm.prompt.trim(),
        settings,
        images: stored,
        ...(text ? { text } : {}),
        ...(estimate?.status === 'ok'
          ? { price: formatUSD(estimate.usd) }
          : {}),
        durationMs: Date.now() - started,
      }
      const next = prependStudioRecord(historyRef.current, record)
      historyRef.current = next.records
      setHistory(next.records)
      if (next.dropped.length) {
        void deleteStudioRecordAssets(next.dropped).catch(() => undefined)
      }
      setLatestId(record.id)
    } catch (caught) {
      if (!controller.signal.aborted) {
        setError(caught instanceof Error ? caught : new Error(String(caught)))
      }
    } finally {
      if (abort.current === controller) abort.current = null
      setBusy(false)
    }
  }

  const removeRecords = (records: StudioRecord[]) => {
    const ids = new Set(records.map((record) => record.id))
    setHistory((current) => current.filter((record) => !ids.has(record.id)))
    if (latestId && ids.has(latestId)) setLatestId(null)
    void deleteStudioRecordAssets(records).catch(() => undefined)
  }

  const latest = history.find((record) => record.id === latestId)

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-4 overflow-auto p-3 md:p-5 lg:flex-row lg:items-start'>
      <aside className='bg-card w-full shrink-0 space-y-4 rounded-xl border p-4 lg:sticky lg:top-0 lg:w-[400px]'>
        <div>
          <h1 className='text-base font-semibold'>{t('Image Studio')}</h1>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Generate images with NovelAI, GPT and Gemini models. Each request is charged to your balance at the selected group price.'
            )}
          </p>
        </div>
        {pricing.isError && (
          <StudioError
            error={
              pricing.error instanceof Error
                ? pricing.error
                : new Error(t('Failed to load models'))
            }
          />
        )}
        {pricing.isSuccess && catalog.length === 0 && (
          <p role='status' className='text-muted-foreground text-sm'>
            {t('No image models are available to your account.')}
          </p>
        )}
        <StudioControls
          catalog={catalog}
          model={model}
          form={effectiveForm}
          inputs={inputs}
          groupRatio={(name) => groupRatioOf(pricing.data, name)}
          disabled={busy}
          onFormChange={updateForm}
          onInputsChange={(patch) =>
            setInputs((current) => ({ ...current, ...patch }))
          }
        />
        <div className='space-y-3 border-t pt-4'>
          <EstimateLine estimate={estimate} />
          {problem && model && (
            <p role='status' className='text-muted-foreground text-xs'>
              {t(problem)}
            </p>
          )}
          <div className='flex gap-2'>
            <Button
              className='flex-1'
              disabled={busy || !!problem || pricing.isLoading}
              onClick={() => void generate()}
            >
              {t(busy ? 'Generating...' : 'Generate')}
            </Button>
            {busy && (
              <Button variant='outline' onClick={() => abort.current?.abort()}>
                {t('Stop waiting')}
              </Button>
            )}
          </div>
          {busy && (
            <p className='text-muted-foreground text-xs'>
              {t(
                'Stopping only stops waiting; a request the provider already accepted may still be charged.'
              )}
            </p>
          )}
        </div>
      </aside>
      <section className='min-w-0 flex-1 space-y-4'>
        {error && <StudioError error={error} />}
        <StudioGallery
          latest={latest}
          history={history}
          disabled={busy}
          onReuse={(record) => {
            setForm((current) =>
              restoreStudioForm({
                ...current,
                ...record.settings,
                model: record.model,
                group: record.group,
                prompt: record.prompt,
              })
            )
            setInputs({ characterRefs: [] })
          }}
          onDelete={(record) => removeRecords([record])}
          onClear={() => removeRecords(history)}
        />
      </section>
    </div>
  )
}
