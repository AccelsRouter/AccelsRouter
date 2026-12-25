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
] as const

type SyncFieldKey = (typeof SYNC_FIELDS)[number]['key']

// Matching rule and square visibility change how the model is routed and exposed, so they
// stay off until an administrator asks for them explicitly.
const DEFAULT_SYNC_FIELDS: SyncFieldKey[] = [
  'description',
  'icon',
  'tags',
  'vendor_id',
  'endpoints',
  'sync_official',
]

interface ModelConfigSyncDialogProps {
  model: Pick<Model, 'id' | 'model_name'>
  onClose: () => void
  onSuccess?: () => void
}

// Only the metadata of the target model is rewritten: its name stays, so channels,
// pricing and access rules that key off the model name are untouched.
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

export function ModelConfigSyncDialog(props: ModelConfigSyncDialogProps) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [sourceId, setSourceId] = useState<number | null>(null)
  const [selected, setSelected] = useState<SyncFieldKey[]>(DEFAULT_SYNC_FIELDS)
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
      return response.data
    },
    onSuccess: async () => {
      await invalidateVendorData(client)
      toast.success(t('Configuration synced'))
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
        'Overwrite parts of "{{name}}" with the configuration of another model. The model name and its pricing are kept.',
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
            {SYNC_FIELDS.map((field) => (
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
