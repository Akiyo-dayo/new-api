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
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { downloadBlob } from '@/features/playground/lib/media/requests'
import { loadAsset } from '@/features/playground/lib/storage/assets'
import { toIntlLocale } from '@/i18n/languages'
import { handleServerError } from '@/lib/handle-server-error'

import {
  STUDIO_ASSET_SESSION,
  type StudioRecord,
  type StudioStoredImage,
} from '../lib/history'
import { StudioRequestError } from '../lib/requests'

function useImageURL(image: StudioStoredImage): string | undefined {
  const [url, setURL] = useState(image.url)
  useEffect(() => {
    if (image.url) {
      setURL(image.url)
      return
    }
    let cancelled = false
    let objectURL: string | undefined
    void loadAsset(STUDIO_ASSET_SESSION, image.id)
      .then((blob) => {
        if (cancelled || !blob) return
        objectURL = URL.createObjectURL(blob)
        setURL(objectURL)
      })
      .catch(handleServerError)
    return () => {
      cancelled = true
      if (objectURL) URL.revokeObjectURL(objectURL)
    }
  }, [image.id, image.url])
  return url
}

function extensionOf(mime: string) {
  return mime === 'image/jpeg' ? 'jpg' : (mime.split('/')[1] ?? 'png')
}

function StudioImageTile(props: {
  image: StudioStoredImage
  alt: string
  large?: boolean
  onOpen?: () => void
}) {
  const { t } = useTranslation()
  const url = useImageURL(props.image)
  if (!url) {
    return (
      <div className='bg-muted text-muted-foreground flex aspect-square items-center justify-center rounded-lg p-2 text-center text-xs'>
        {t('Saved media is unavailable in this browser.')}
      </div>
    )
  }
  const download = () => {
    if (!url.startsWith('blob:')) {
      window.open(url, '_blank', 'noopener,noreferrer')
      return
    }
    void fetch(url)
      .then((result) => result.blob())
      .then((blob) =>
        downloadBlob(
          blob,
          `image-studio-${props.image.id.slice(0, 8)}.${extensionOf(props.image.mime)}`
        )
      )
      .catch(handleServerError)
  }
  return (
    <figure className='group relative'>
      <button
        type='button'
        className='block w-full cursor-zoom-in'
        onClick={props.onOpen}
        aria-label={t('View image')}
      >
        <img
          src={url}
          alt={props.alt}
          loading='lazy'
          className={
            props.large
              ? 'bg-muted max-h-[70vh] w-full rounded-lg object-contain'
              : 'bg-muted aspect-square w-full rounded-lg object-cover'
          }
        />
      </button>
      <Button
        size='xs'
        variant='secondary'
        className='absolute right-2 bottom-2 opacity-90'
        onClick={download}
      >
        {t('Download')}
      </Button>
    </figure>
  )
}

export function StudioError(props: { error: Error }) {
  const { t } = useTranslation()
  const status =
    props.error instanceof StudioRequestError ? props.error.status : undefined
  const raw =
    props.error instanceof StudioRequestError ? props.error.raw.trim() : ''
  return (
    <div
      role='alert'
      className='border-destructive/40 bg-destructive/5 space-y-2 rounded-xl border p-4'
    >
      <p className='text-destructive text-sm font-medium'>
        {status
          ? `${t('Request failed')} · HTTP ${status}`
          : t('Request failed')}
      </p>
      <p className='text-sm break-words whitespace-pre-wrap'>
        {props.error.message}
      </p>
      {raw && raw !== props.error.message && (
        <details className='text-xs'>
          <summary className='text-muted-foreground cursor-pointer'>
            {t('Raw response')}
          </summary>
          <pre className='bg-muted mt-2 max-h-64 overflow-auto rounded-md p-2 break-all whitespace-pre-wrap'>
            {raw.slice(0, 8000)}
          </pre>
        </details>
      )}
    </div>
  )
}

function RecordMeta(props: { record: StudioRecord }) {
  const { t, i18n } = useTranslation()
  const { record } = props
  const settings = record.settings
  const details: string[] = []
  if (record.kind === 'nai') {
    details.push(`${settings.width}×${settings.height}`)
    details.push(`${t('Steps')} ${settings.steps}`)
    if (settings.seed) details.push(`${t('Seed')} ${settings.seed}`)
  } else if (record.kind === 'gpt' && settings.gptSize) {
    details.push(settings.gptSize)
  }
  return (
    <div className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs'>
      <Badge variant='outline'>{record.model}</Badge>
      <span>{record.group}</span>
      {details.map((item) => (
        <span key={item}>{item}</span>
      ))}
      {record.price && <span>{record.price}</span>}
      <span>{`${(record.durationMs / 1000).toFixed(1)}s`}</span>
      <span>
        {new Date(record.createdAt).toLocaleString(
          toIntlLocale(i18n.resolvedLanguage || i18n.language)
        )}
      </span>
    </div>
  )
}

export function StudioGallery(props: {
  latest: StudioRecord | undefined
  history: StudioRecord[]
  disabled: boolean
  onReuse: (record: StudioRecord) => void
  onDelete: (record: StudioRecord) => void
  onClear: () => void
}) {
  const { t } = useTranslation()
  const [viewing, setViewing] = useState<{
    record: StudioRecord
    image: StudioStoredImage
  } | null>(null)
  const { latest, history } = props

  return (
    <div className='space-y-6'>
      {latest && (
        <section className='bg-card space-y-3 rounded-xl border p-4'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <h2 className='text-sm font-medium'>{t('Latest result')}</h2>
            <Button
              size='sm'
              variant='outline'
              disabled={props.disabled}
              onClick={() => props.onReuse(latest)}
            >
              {t('Reuse settings')}
            </Button>
          </div>
          <RecordMeta record={latest} />
          <div
            className={
              latest.images.length > 1
                ? 'grid gap-3 sm:grid-cols-2'
                : 'grid gap-3'
            }
          >
            {latest.images.map((image) => (
              <StudioImageTile
                key={image.id}
                image={image}
                alt={latest.prompt}
                large
                onOpen={() => setViewing({ record: latest, image })}
              />
            ))}
          </div>
          {latest.text && (
            <p className='text-muted-foreground text-sm whitespace-pre-wrap'>
              {latest.text}
            </p>
          )}
        </section>
      )}

      <section className='space-y-3'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <h2 className='text-sm font-medium'>
            {`${t('History')} (${history.length})`}
          </h2>
          {history.length > 0 && (
            <Button
              size='sm'
              variant='ghost'
              disabled={props.disabled}
              onClick={props.onClear}
            >
              {t('Clear history')}
            </Button>
          )}
        </div>
        <p className='text-muted-foreground text-xs'>
          {t(
            'History is kept only in this browser. Clearing site data or switching devices removes it.'
          )}
        </p>
        {history.length === 0 ? (
          <p className='text-muted-foreground rounded-xl border border-dashed p-6 text-center text-sm'>
            {t('Generated images will appear here.')}
          </p>
        ) : (
          <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-4'>
            {history.map((record) => (
              <article
                key={record.id}
                className='bg-card space-y-2 rounded-xl border p-2'
              >
                <div
                  className={
                    record.images.length > 1
                      ? 'grid grid-cols-2 gap-1'
                      : 'grid gap-1'
                  }
                >
                  {record.images.map((image) => (
                    <StudioImageTile
                      key={image.id}
                      image={image}
                      alt={record.prompt}
                      onOpen={() => setViewing({ record, image })}
                    />
                  ))}
                </div>
                <p className='line-clamp-2 text-xs' title={record.prompt}>
                  {record.prompt}
                </p>
                <p className='text-muted-foreground truncate text-[11px]'>
                  {record.model}
                  {record.price ? ` · ${record.price}` : ''}
                </p>
                <div className='flex gap-1'>
                  <Button
                    size='xs'
                    variant='outline'
                    disabled={props.disabled}
                    onClick={() => props.onReuse(record)}
                  >
                    {t('Reuse')}
                  </Button>
                  <Button
                    size='xs'
                    variant='ghost'
                    disabled={props.disabled}
                    onClick={() => props.onDelete(record)}
                  >
                    {t('Delete')}
                  </Button>
                </div>
              </article>
            ))}
          </div>
        )}
      </section>

      <Dialog
        open={viewing !== null}
        onOpenChange={(open) => {
          if (!open) setViewing(null)
        }}
      >
        <DialogContent className='sm:max-w-4xl'>
          <DialogHeader>
            <DialogTitle>{t('Image details')}</DialogTitle>
            <DialogDescription className='break-words whitespace-pre-wrap'>
              {viewing?.record.prompt}
            </DialogDescription>
          </DialogHeader>
          {viewing && (
            <div className='space-y-3'>
              <StudioImageTile
                image={viewing.image}
                alt={viewing.record.prompt}
                large
              />
              <RecordMeta record={viewing.record} />
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
