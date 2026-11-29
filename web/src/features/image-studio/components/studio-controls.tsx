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
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  NativeSelect,
  NativeSelectOptGroup,
  NativeSelectOption,
} from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { blobDataURL } from '@/features/playground/lib/storage/assets'
import { handleServerError } from '@/lib/handle-server-error'

import type { StudioKind, StudioModel } from '../lib/catalog'
import {
  GPT_SIZES,
  MAX_INPUT_IMAGE_BYTES,
  NAI_MAX_REFS,
  NAI_SAMPLERS,
  NAI_SIZE_PRESETS,
} from '../lib/constants'
import type {
  CharacterReference,
  StudioForm,
  StudioInputs,
} from '../lib/requests'

const KIND_LABELS: Record<StudioKind, string> = {
  nai: 'NovelAI',
  gpt: 'GPT Image',
  gemini: 'Gemini Image',
}

const REFERENCE_TYPES: CharacterReference['description'][] = [
  'character&style',
  'character',
  'style',
]

async function readImageFile(file: File | undefined): Promise<string | null> {
  if (!file) return null
  if (!file.type.startsWith('image/')) {
    throw new Error('Select an image file')
  }
  if (file.size > MAX_INPUT_IMAGE_BYTES) {
    throw new Error('Images must be 8 MB or smaller')
  }
  return blobDataURL(file)
}

function NumberField(props: {
  id: string
  label: string
  value: number
  min?: number
  max?: number
  step?: number
  disabled?: boolean
  onChange: (value: number) => void
}) {
  return (
    <div className='space-y-1.5'>
      <Label htmlFor={props.id}>{props.label}</Label>
      <Input
        id={props.id}
        type='number'
        inputMode='decimal'
        value={Number.isFinite(props.value) ? props.value : ''}
        min={props.min}
        max={props.max}
        step={props.step}
        disabled={props.disabled}
        onChange={(event) => props.onChange(event.target.valueAsNumber)}
      />
    </div>
  )
}

export function StudioControls(props: {
  catalog: StudioModel[]
  model: StudioModel | undefined
  form: StudioForm
  inputs: StudioInputs
  groupRatio: (group: string) => number
  disabled: boolean
  onFormChange: (patch: Partial<StudioForm>) => void
  onInputsChange: (patch: Partial<StudioInputs>) => void
}) {
  const { t } = useTranslation()
  const { form, inputs, model, disabled } = props
  const kind = model?.kind
  const set = props.onFormChange

  const reportFileError = (error: unknown) =>
    handleServerError(
      error instanceof Error ? new Error(t(error.message)) : error
    )

  const pickSource = async (file: File | undefined) => {
    try {
      const dataURL = await readImageFile(file)
      props.onInputsChange({
        sourceImage: dataURL ?? undefined,
        sourceFile: dataURL ? file : undefined,
      })
    } catch (error) {
      reportFileError(error)
    }
  }

  const addReference = async (file: File | undefined) => {
    try {
      const image = await readImageFile(file)
      if (!image) return
      const reference: CharacterReference = {
        id: crypto.randomUUID(),
        image,
        description: 'character&style',
        strength: 1,
      }
      props.onInputsChange({
        characterRefs: [...inputs.characterRefs, reference].slice(
          0,
          NAI_MAX_REFS
        ),
      })
    } catch (error) {
      reportFileError(error)
    }
  }

  const updateReference = (index: number, patch: Partial<CharacterReference>) =>
    props.onInputsChange({
      characterRefs: inputs.characterRefs.map((ref, position) =>
        position === index ? { ...ref, ...patch } : ref
      ),
    })

  return (
    <div className='space-y-4'>
      <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-1 xl:grid-cols-2'>
        <div className='space-y-1.5'>
          <Label htmlFor='studio-model'>{t('Model')}</Label>
          <NativeSelect
            id='studio-model'
            className='w-full'
            value={model?.name ?? ''}
            disabled={disabled || props.catalog.length === 0}
            onChange={(event) => set({ model: event.target.value })}
          >
            {(['nai', 'gpt', 'gemini'] as const).map((group) => {
              const models = props.catalog.filter((item) => item.kind === group)
              if (models.length === 0) return null
              return (
                <NativeSelectOptGroup key={group} label={KIND_LABELS[group]}>
                  {models.map((item) => (
                    <NativeSelectOption key={item.name} value={item.name}>
                      {item.name}
                    </NativeSelectOption>
                  ))}
                </NativeSelectOptGroup>
              )
            })}
          </NativeSelect>
        </div>
        <div className='space-y-1.5'>
          <Label htmlFor='studio-group'>{t('Group')}</Label>
          <NativeSelect
            id='studio-group'
            className='w-full'
            value={form.group}
            disabled={disabled || !model}
            onChange={(event) => set({ group: event.target.value })}
          >
            {(model?.groups ?? []).map((group) => (
              <NativeSelectOption key={group} value={group}>
                {`${group} ×${props.groupRatio(group)}`}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </div>
      </div>

      <div className='space-y-1.5'>
        <Label htmlFor='studio-prompt'>{t('Image prompt')}</Label>
        <Textarea
          id='studio-prompt'
          rows={5}
          maxLength={40_000}
          value={form.prompt}
          disabled={disabled}
          placeholder={
            kind === 'nai'
              ? '1girl, blue eyes, city at night, best quality'
              : t('Describe the image you want')
          }
          onChange={(event) => set({ prompt: event.target.value })}
        />
      </div>

      {kind === 'nai' && (
        <>
          <div className='space-y-1.5'>
            <Label htmlFor='studio-negative'>{t('Negative prompt')}</Label>
            <Textarea
              id='studio-negative'
              rows={2}
              maxLength={40_000}
              value={form.negativePrompt}
              disabled={disabled}
              placeholder='lowres, bad anatomy, bad hands'
              onChange={(event) => set({ negativePrompt: event.target.value })}
            />
          </div>

          <div className='flex flex-wrap gap-2'>
            {(['txt2img', 'img2img'] as const).map((mode) => (
              <Button
                key={mode}
                size='sm'
                variant={form.naiMode === mode ? 'secondary' : 'outline'}
                aria-pressed={form.naiMode === mode}
                disabled={disabled}
                onClick={() => set({ naiMode: mode })}
              >
                {t(mode === 'txt2img' ? 'Text to image' : 'Image to image')}
              </Button>
            ))}
          </div>

          <fieldset className='space-y-2' disabled={disabled}>
            <legend className='text-sm font-medium'>{t('Size')}</legend>
            <div className='flex flex-wrap gap-2'>
              {NAI_SIZE_PRESETS.map((preset) => {
                const active =
                  form.width === preset.width && form.height === preset.height
                return (
                  <Button
                    key={preset.label}
                    size='sm'
                    variant={active ? 'secondary' : 'outline'}
                    aria-pressed={active}
                    onClick={() =>
                      set({ width: preset.width, height: preset.height })
                    }
                  >
                    {`${t(preset.label)} ${preset.width}×${preset.height}`}
                  </Button>
                )
              })}
            </div>
            <div className='grid grid-cols-2 gap-3'>
              <NumberField
                id='studio-width'
                label={t('Width')}
                value={form.width}
                min={64}
                max={2048}
                step={64}
                onChange={(width) => set({ width })}
              />
              <NumberField
                id='studio-height'
                label={t('Height')}
                value={form.height}
                min={64}
                max={2048}
                step={64}
                onChange={(height) => set({ height })}
              />
            </div>
          </fieldset>

          <div className='grid grid-cols-2 gap-3'>
            <NumberField
              id='studio-steps'
              label={t('Steps')}
              value={form.steps}
              min={1}
              max={50}
              step={1}
              disabled={disabled}
              onChange={(steps) => set({ steps })}
            />
            <NumberField
              id='studio-scale'
              label={t('Prompt guidance')}
              value={form.scale}
              min={0}
              max={10}
              step={0.1}
              disabled={disabled}
              onChange={(scale) => set({ scale })}
            />
            <div className='space-y-1.5'>
              <Label htmlFor='studio-sampler'>{t('Sampler')}</Label>
              <NativeSelect
                id='studio-sampler'
                className='w-full'
                value={form.sampler}
                disabled={disabled}
                onChange={(event) => set({ sampler: event.target.value })}
              >
                {NAI_SAMPLERS.map((sampler) => (
                  <NativeSelectOption key={sampler} value={sampler}>
                    {sampler}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </div>
            <NumberField
              id='studio-count'
              label={t('Image count')}
              value={form.count}
              min={1}
              max={4}
              step={1}
              disabled={disabled}
              onChange={(count) => set({ count })}
            />
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='studio-seed'>{t('Seed')}</Label>
            <div className='flex gap-2'>
              <Input
                id='studio-seed'
                inputMode='numeric'
                placeholder={t('Random')}
                value={form.seed}
                disabled={disabled}
                onChange={(event) =>
                  set({ seed: event.target.value.replaceAll(/[^\d]/g, '') })
                }
              />
              <Button
                variant='outline'
                disabled={disabled}
                onClick={() =>
                  set({ seed: String(Math.floor(Math.random() * 4294967288)) })
                }
              >
                {t('Random seed')}
              </Button>
            </div>
          </div>

          {form.naiMode === 'img2img' ? (
            <div className='space-y-3 rounded-lg border p-3'>
              <SourceImagePicker
                label={t('Source image')}
                value={inputs.sourceImage}
                disabled={disabled}
                onPick={pickSource}
              />
              <div className='grid grid-cols-2 gap-3'>
                <NumberField
                  id='studio-strength'
                  label={t('Strength')}
                  value={form.strength}
                  min={0.01}
                  max={0.99}
                  step={0.01}
                  disabled={disabled}
                  onChange={(strength) => set({ strength })}
                />
                <NumberField
                  id='studio-noise'
                  label={t('Noise')}
                  value={form.noise}
                  min={0}
                  max={0.99}
                  step={0.01}
                  disabled={disabled}
                  onChange={(noise) => set({ noise })}
                />
              </div>
            </div>
          ) : (
            <div className='space-y-3 rounded-lg border p-3'>
              <div className='flex items-center justify-between gap-2'>
                <p className='text-sm font-medium'>
                  {t('Character reference')}
                </p>
                <span className='text-muted-foreground text-xs'>
                  {`${inputs.characterRefs.length}/${NAI_MAX_REFS}`}
                </span>
              </div>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Each reference image costs 5 Anlas per image and ends the free V5 generation.'
                )}
              </p>
              {inputs.characterRefs.map((ref, index) => (
                <div key={ref.id} className='flex items-start gap-3'>
                  <img
                    src={ref.image}
                    alt={t('Reference image')}
                    className='size-16 shrink-0 rounded-md border object-cover'
                  />
                  <div className='grid flex-1 grid-cols-2 gap-2'>
                    <NativeSelect
                      aria-label={t('Reference type')}
                      className='col-span-2 w-full'
                      size='sm'
                      value={ref.description}
                      disabled={disabled}
                      onChange={(event) =>
                        updateReference(index, {
                          description: event.target
                            .value as CharacterReference['description'],
                        })
                      }
                    >
                      {REFERENCE_TYPES.map((type) => (
                        <NativeSelectOption key={type} value={type}>
                          {t(
                            {
                              'character&style': 'Character and style',
                              character: 'Character',
                              style: 'Style',
                            }[type]
                          )}
                        </NativeSelectOption>
                      ))}
                    </NativeSelect>
                    <Input
                      aria-label={t('Strength')}
                      type='number'
                      min={0}
                      max={5}
                      step={0.1}
                      value={ref.strength}
                      disabled={disabled}
                      onChange={(event) =>
                        updateReference(index, {
                          strength: event.target.valueAsNumber,
                        })
                      }
                    />
                    <Button
                      size='sm'
                      variant='ghost'
                      disabled={disabled}
                      onClick={() =>
                        props.onInputsChange({
                          characterRefs: inputs.characterRefs.filter(
                            (_, position) => position !== index
                          ),
                        })
                      }
                    >
                      {t('Remove')}
                    </Button>
                  </div>
                </div>
              ))}
              {inputs.characterRefs.length < NAI_MAX_REFS && (
                <Input
                  aria-label={t('Add reference image')}
                  type='file'
                  accept='image/png,image/jpeg,image/webp'
                  disabled={disabled}
                  onChange={(event) => {
                    void addReference(event.target.files?.[0])
                    event.target.value = ''
                  }}
                />
              )}
            </div>
          )}
        </>
      )}

      {kind === 'gpt' && (
        <>
          <div className='space-y-1.5'>
            <Label htmlFor='studio-gpt-size'>{t('Size')}</Label>
            <NativeSelect
              id='studio-gpt-size'
              className='w-full'
              value={form.gptSize}
              disabled={disabled}
              onChange={(event) => set({ gptSize: event.target.value })}
            >
              {GPT_SIZES.map((size) => (
                <NativeSelectOption key={size || 'auto'} value={size}>
                  {size || t('Provider default')}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </div>
          <SourceImagePicker
            label={t('Reference image (optional, edits the image)')}
            value={inputs.sourceImage}
            disabled={disabled}
            onPick={pickSource}
          />
        </>
      )}

      {kind === 'gemini' && (
        <SourceImagePicker
          label={t('Reference image (optional)')}
          value={inputs.sourceImage}
          disabled={disabled}
          onPick={pickSource}
        />
      )}
    </div>
  )
}

function SourceImagePicker(props: {
  label: string
  value?: string
  disabled: boolean
  onPick: (file: File | undefined) => void
}) {
  const { t } = useTranslation()
  return (
    <div className='space-y-1.5'>
      <Label htmlFor='studio-source'>{props.label}</Label>
      <div className='flex items-center gap-3'>
        {props.value && (
          <img
            src={props.value}
            alt={props.label}
            className='size-16 shrink-0 rounded-md border object-cover'
          />
        )}
        <Input
          id='studio-source'
          type='file'
          accept='image/png,image/jpeg,image/webp'
          disabled={props.disabled}
          onChange={(event) => {
            props.onPick(event.target.files?.[0])
            event.target.value = ''
          }}
        />
        {props.value && (
          <Button
            size='sm'
            variant='ghost'
            disabled={props.disabled}
            onClick={() => props.onPick(undefined)}
          >
            {t('Remove')}
          </Button>
        )}
      </div>
    </div>
  )
}
