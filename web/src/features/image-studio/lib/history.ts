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
import {
  deleteAsset,
  saveAsset,
} from '@/features/playground/lib/storage/assets'

import { STUDIO_KINDS, type StudioKind } from './catalog'
import { base64Blob, type StudioForm, type StudioImage } from './requests'

/**
 * History stays in this browser: record metadata in localStorage (per user),
 * image bytes in the playground's IndexedDB asset store under one session id.
 */
export const STUDIO_ASSET_SESSION = 'image-studio'
export const MAX_STUDIO_RECORDS = 60

export type StudioStoredImage = {
  id: string
  mime: string
  /** Set when the provider returned a link instead of bytes. */
  url?: string
}

export type StudioRecord = {
  id: string
  createdAt: number
  kind: StudioKind
  model: string
  group: string
  prompt: string
  settings: Partial<StudioForm>
  images: StudioStoredImage[]
  text?: string
  price?: string
  durationMs: number
}

function historyKey(userId: number | string) {
  return `image-studio:history:${userId}`
}

function formKey(userId: number | string) {
  return `image-studio:form:${userId}`
}

function isRecord(value: unknown): value is StudioRecord {
  if (!value || typeof value !== 'object') return false
  const record = value as Partial<StudioRecord>
  return (
    typeof record.id === 'string' &&
    typeof record.createdAt === 'number' &&
    STUDIO_KINDS.includes(record.kind as StudioKind) &&
    typeof record.model === 'string' &&
    typeof record.prompt === 'string' &&
    Array.isArray(record.images) &&
    record.images.every(
      (image) =>
        image &&
        typeof image.id === 'string' &&
        typeof image.mime === 'string' &&
        (image.url === undefined || /^https?:\/\//i.test(image.url))
    )
  )
}

export function loadStudioHistory(userId: number | string): StudioRecord[] {
  try {
    const parsed: unknown = JSON.parse(
      localStorage.getItem(historyKey(userId)) ?? '[]'
    )
    return Array.isArray(parsed) ? parsed.filter(isRecord) : []
  } catch {
    return []
  }
}

export function saveStudioHistory(
  userId: number | string,
  records: StudioRecord[]
): void {
  try {
    localStorage.setItem(historyKey(userId), JSON.stringify(records))
  } catch {
    // Storage full or blocked: the session keeps working without history.
  }
}

export function loadStudioForm(
  userId: number | string
): Partial<StudioForm> | null {
  try {
    const parsed: unknown = JSON.parse(
      localStorage.getItem(formKey(userId)) ?? 'null'
    )
    return parsed && typeof parsed === 'object'
      ? (parsed as Partial<StudioForm>)
      : null
  } catch {
    return null
  }
}

export function saveStudioForm(userId: number | string, form: StudioForm) {
  try {
    localStorage.setItem(formKey(userId), JSON.stringify(form))
  } catch {
    // ignore: a convenience only
  }
}

/** Store returned images; bytes go to IndexedDB, links are kept as links. */
export async function storeStudioImages(
  images: StudioImage[]
): Promise<StudioStoredImage[]> {
  const stored: StudioStoredImage[] = []
  for (const image of images) {
    const id = crypto.randomUUID()
    if (image.b64) {
      await saveAsset(
        STUDIO_ASSET_SESSION,
        id,
        base64Blob(image.b64, image.mime)
      )
      stored.push({ id, mime: image.mime })
    } else if (image.url) {
      stored.push({ id, mime: image.mime, url: image.url })
    }
  }
  return stored
}

/** Newest first, capped; returns the records that fell off the end. */
export function prependStudioRecord(
  records: StudioRecord[],
  record: StudioRecord
): { records: StudioRecord[]; dropped: StudioRecord[] } {
  const next = [record, ...records.filter((item) => item.id !== record.id)]
  return {
    records: next.slice(0, MAX_STUDIO_RECORDS),
    dropped: next.slice(MAX_STUDIO_RECORDS),
  }
}

export async function deleteStudioRecordAssets(
  records: StudioRecord[]
): Promise<void> {
  for (const record of records) {
    for (const image of record.images) {
      if (!image.url) await deleteAsset(STUDIO_ASSET_SESSION, image.id)
    }
  }
}
