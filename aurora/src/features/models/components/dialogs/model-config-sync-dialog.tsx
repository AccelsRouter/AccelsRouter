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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Checkbox } from '@/components/ui/checkbox'
import { Combobox } from '@/components/ui/combobox'
import { Label } from '@/components/ui/label'
import { searchChannels, updateChannel } from '@/features/channels/api'
import { channelsQueryKeys } from '@/features/channels/lib/channel-actions'
import {
  getModelPricing,
  invalidateModelPricing,
  saveModelPricing,
  useCanEditModelPricing,
  type ModelPricingConfig,
} from '@/features/model-pricing/api'
import type { PricingValues } from '@/features/model-pricing/pricing'
import {
  createServerError,
  getServerErrorMessage,
} from '@/lib/server-error-message'

import { getModel, getModels, updateModel } from '../../api'
import { modelsQueryKeys } from '../../lib'
import type { Model } from '../../types'
import { invalidateVendorData } from '../../vendor-api'

const SYNC_FIELDS = [
  { key: 'description', label: 'Description' },
  { key: 'icon', label: 'Icon' },
  { key: 'tags', label: 'Tags' },
  { key: 'vendor_id', label: 'Vendor' },
  { key: 'endpoints', label: 'Endpoints' },
  { key: 'name_rule', label: 'Name Rule' },
  { key: 'status', label: 'Model square visibility' },
  { key: 'sync_official', label: 'Allow metadata sync' },
  { key: 'channels', label: 'Channels & groups' },
  { key: 'pricing', label: 'Pricing' },
] as const

type SyncFieldKey = (typeof SYNC_FIELDS)[number]['key']

// Matching rule, square visibility, channels and pricing change how the model is routed,
// exposed and billed, so they stay off until an administrator asks for them explicitly.
const DEFAULT_SYNC_FIELDS: SyncFieldKey[] = [
  'description',
  'icon',
  'tags',
  'vendor_id',
  'endpoints',
  'sync_official',
  'channels',
]

interface ModelConfigSyncDialogProps {
  model: Pick<Model, 'id' | 'model_name'>
  onClose: () => void
  onSuccess?: () => void
}

// Pricing is stored per model name in the model_pricing option, not on the model record,
// so it is copied as a separate write. The source only carries explicit overrides: a
// model that merely inherits the global ratios has nothing to hand over.
type PricingSyncOutcome =
  | { status: 'none' }
  | { status: 'copied' }
  | { status: 'partial'; reason: string }
  | { status: 'failed'; reason: string }

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

// A task price reads usage facts such as u("resolution") that only a model declared by a
// task plugin can report. The server rejects such an expression on a chat-only model, so
// the ratios are copied on their own and the expression is reported as skipped.
function withoutBillingExpression(pricing: PricingValues): PricingValues {
  const rest = { ...pricing }
  delete rest['billing_setting.billing_expr']
  delete rest['billing_setting.billing_mode']
  delete rest['billing_setting.plugin_billing_expr']
  return rest
}

async function copyPricing(
  sourceName: string,
  targetName: string
): Promise<PricingSyncOutcome> {
  let config: ModelPricingConfig
  try {
    config = await getModelPricing([sourceName, targetName])
  } catch (error) {
    return { status: 'failed', reason: errorText(error) }
  }
  const source = config.entries.find((entry) => entry.model_name === sourceName)
  const configured = source?.configured ?? {}
  if (!Object.keys(configured).length) return { status: 'none' }
  const target = config.entries.find((entry) => entry.model_name === targetName)
  const save = (pricing: PricingValues) =>
    saveModelPricing([
      {
        model_name: targetName,
        expected_version: target?.version ?? config.empty_version,
        pricing,
      },
    ])
  try {
    await save({ ...configured })
    return { status: 'copied' }
  } catch (error) {
    const reason = errorText(error)
    const reduced = withoutBillingExpression(configured)
    // Nothing narrower to copy: the source override is the expression alone, or the
    // save failed for an unrelated reason. Report the server message as it is.
    if (
      !Object.keys(reduced).length ||
      Object.keys(reduced).length === Object.keys(configured).length
    ) {
      return { status: 'failed', reason }
    }
    // A rejected save rolls back, so the target version is unchanged and the
    // narrower retry keeps the same expected version.
    try {
      await save(reduced)
      return { status: 'partial', reason }
    } catch {
      return { status: 'failed', reason }
    }
  }
}

// Only the selected fields of the target model are rewritten and its name never changes,
// so channels and access rules that key off the model name stay intact.
function mergeConfig(
  target: Model,
  source: Model,
  selected: SyncFieldKey[]
): Partial<Model> & { id: number } {
  const wants = (key: SyncFieldKey) => selected.includes(key)
  return {
    id: target.id,
    model_name: target.model_name,
    description: wants('description')
      ? (source.description ?? '')
      : (target.description ?? ''),
    icon: wants('icon') ? (source.icon ?? '') : (target.icon ?? ''),
    tags: wants('tags') ? (source.tags ?? '') : (target.tags ?? ''),
    vendor_id: wants('vendor_id')
      ? (source.vendor_id ?? 0)
      : (target.vendor_id ?? 0),
    endpoints: wants('endpoints')
      ? (source.endpoints ?? '')
      : (target.endpoints ?? ''),
    name_rule: wants('name_rule')
      ? (source.name_rule ?? 0)
      : (target.name_rule ?? 0),
    status: wants('status') ? source.status : target.status,
    sync_official: wants('sync_official')
      ? source.sync_official
      : target.sync_official,
    enable_groups: target.enable_groups ?? [],
    quota_types: target.quota_types ?? [],
  }
}

// Channels and groups are derived from the channels that actually serve a model name, so
// the only way to give the target the same availability is to add its name to the model
// list of every channel that serves the source. Group access follows automatically.
async function copyChannels(
  sourceName: string,
  targetName: string,
  t: ReturnType<typeof useTranslation>['t']
): Promise<{ total: number; updated: number }> {
  const response = await searchChannels({
    model: sourceName,
    page_size: 1000,
  })
  if (!response.success) {
    throw createServerError(response, t('Failed to load channels'))
  }
  const channels = response.data?.items ?? []
  let updated = 0
  for (const channel of channels) {
    const names = (channel.models ?? '')
      .split(',')
      .map((name) => name.trim())
      .filter(Boolean)
    if (names.includes(targetName)) continue
    const result = await updateChannel(channel.id, {
      models: [...names, targetName].join(','),
    })
    if (!result.success) {
      throw createServerError(
        result,
        t('Failed to add the model to a channel')
      )
    }
    updated += 1
  }
  return { total: channels.length, updated }
}

export function ModelConfigSyncDialog(props: ModelConfigSyncDialogProps) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const canPrice = useCanEditModelPricing()
  const [sourceId, setSourceId] = useState<number | null>(null)
  const [selected, setSelected] = useState<SyncFieldKey[]>(() =>
    canPrice ? [...DEFAULT_SYNC_FIELDS, 'pricing'] : [...DEFAULT_SYNC_FIELDS]
  )
  // Pricing lives behind a super-admin only option endpoint, so it is not offered to
  // administrators who could not save it anyway.
  const visibleFields = canPrice
    ? SYNC_FIELDS
    : SYNC_FIELDS.filter((field) => field.key !== 'pricing')
  const listQuery = useQuery({
    queryKey: modelsQueryKeys.list({ page_size: 500 }),
    queryFn: async () => {
      const response = await getModels({ page_size: 500 })
      if (!response.success) {
        throw createServerError(response, t('Failed to load models'))
      }
      return response.data?.items ?? []
    },
    refetchOnWindowFocus: false,
  })
  const sourceOptions = (listQuery.data ?? [])
    .filter((item) => item.id > 0 && item.id !== props.model.id)
    .map((item) => ({ value: String(item.id), label: item.model_name }))
  const toggleField = (key: SyncFieldKey) => {
    setSelected((current) =>
      current.includes(key)
        ? current.filter((item) => item !== key)
        : [...current, key]
    )
  }
  const mutation = useMutation({
    mutationFn: async () => {
      if (!sourceId) throw new Error(t('Source model is required'))
      const [targetResponse, sourceResponse] = await Promise.all([
        getModel(props.model.id),
        getModel(sourceId),
      ])
      if (!targetResponse.success || !targetResponse.data) {
        throw createServerError(targetResponse, t('Failed to load model'))
      }
      if (!sourceResponse.success || !sourceResponse.data) {
        throw createServerError(sourceResponse, t('Failed to load model'))
      }
      const response = await updateModel(
        mergeConfig(targetResponse.data, sourceResponse.data, selected)
      )
      if (!response.success) {
        throw createServerError(response, t('Failed to sync configuration'))
      }
      // Pricing and channels are independent follow-up writes: one failing must not
      // undo the metadata that was just saved or block the other step.
      let pricing: PricingSyncOutcome | null = null
      if (canPrice && selected.includes('pricing')) {
        pricing = await copyPricing(
          sourceResponse.data.model_name,
          targetResponse.data.model_name
        )
      }
      let channels: { total: number; updated: number } | null = null
      let channelError: string | null = null
      if (selected.includes('channels')) {
        try {
          channels = await copyChannels(
            sourceResponse.data.model_name,
            targetResponse.data.model_name,
            t
          )
        } catch (error) {
          channelError = errorText(error)
        }
      }
      return { pricing, channels, channelError }
    },
    onSuccess: async (data) => {
      await Promise.all([
        invalidateVendorData(client),
        invalidateModelPricing(client),
        client.invalidateQueries({ queryKey: channelsQueryKeys.all }),
      ])
      toast.success(t('Configuration synced'))
      if (data?.pricing?.status === 'none') {
        toast.info(
          t('Pricing not copied: the source model has no configured pricing')
        )
      }
      if (data?.pricing?.status === 'partial') {
        toast.warning(
          t('Pricing copied without the billing expression: {{reason}}', {
            reason: data.pricing.reason,
          })
        )
      }
      if (data?.pricing?.status === 'failed') {
        toast.error(
          t('Pricing not copied: {{reason}}', { reason: data.pricing.reason })
        )
      }
      if (data?.channelError) {
        toast.error(
          t('Channels not synced: {{reason}}', { reason: data.channelError })
        )
      }
      if (data?.channels) {
        if (!data.channels.total) {
          toast.info(t('No channel serves the source model yet'))
        } else if (data.channels.updated) {
          toast.success(
            t('Model added to {{count}} channel(s)', {
              count: data.channels.updated,
            })
          )
        } else {
          toast.info(t('Target model already exists on all channels of the source'))
        }
      }
      props.onSuccess?.()
      props.onClose()
    },
  })
  const errorMessage = mutation.error
    ? getServerErrorMessage(mutation.error, t('Failed to sync configuration'))
    : null
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      title={t('Sync configuration')}
      desc={t(
        'Overwrite parts of "{{name}}" with the configuration of another model. The model name is kept.',
        { name: props.model.model_name }
      )}
      confirmText={t('Sync')}
      disabled={!sourceId || selected.length === 0}
      isLoading={mutation.isPending}
      handleConfirm={() => mutation.mutate()}
    >
      <div className='space-y-4'>
        <div className='space-y-2'>
          <Label>{t('Source model')}</Label>
          <Combobox
            options={sourceOptions}
            value={sourceId ? String(sourceId) : null}
            onValueChange={(value) =>
              setSourceId(value ? Number.parseInt(value) : null)
            }
            className='w-full'
            placeholder={
              listQuery.isPending ? t('Loading...') : t('Select source model')
            }
            aria-label={t('Source model')}
          />
        </div>
        <div className='space-y-2'>
          <Label>{t('Fields to sync')}</Label>
          <div className='grid grid-cols-2 gap-2'>
            {visibleFields.map((field) => (
              <div key={field.key} className='flex items-center gap-2'>
                <Checkbox
                  id={`sync-field-${field.key}`}
                  checked={selected.includes(field.key)}
                  disabled={mutation.isPending}
                  onCheckedChange={() => toggleField(field.key)}
                />
                <Label
                  htmlFor={`sync-field-${field.key}`}
                  className='cursor-pointer font-normal'
                >
                  {t(field.label)}
                </Label>
              </div>
            ))}
          </div>
        </div>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Groups come from channels, so syncing channels also brings the same group access.'
          )}
        </p>
        {listQuery.isError && (
          <p role='alert' className='text-destructive text-sm'>
            {listQuery.error.message}
          </p>
        )}
        {errorMessage && (
          <p role='alert' className='text-destructive text-sm'>
            {errorMessage}
          </p>
        )}
      </div>
    </ConfirmDialog>
  )
}
