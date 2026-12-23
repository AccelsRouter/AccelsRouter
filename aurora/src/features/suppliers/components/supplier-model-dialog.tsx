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
import { useEffect, useMemo } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import { Switch } from '@/components/ui/switch'
import { Dialog } from '@/components/dialog'
import { updateSupplierModel } from '../api'
import {
  SUPPLIER_MODEL_SOURCE_ALL_OPTIONS,
  SUPPLIER_MODEL_SOURCE_OPTIONS,
  optionLabel,
} from '../constants'
import {
  SUPPLIER_MODEL_FORM_DEFAULTS,
  type SupplierModelFormValues,
  getSupplierModelFormSchema,
  supplierModelFormToPayload,
  supplierModelToFormValues,
} from '../lib/model-form'
import type { SupplierModel } from '../types'
import { SelectFormField, TextFormField } from './form-fields'

type SupplierModelDialogProps = {
  supplierId: number
  /** The row being edited; the dialog is closed while this is null. */
  model: SupplierModel | null
  open: boolean
  onOpenChange: (open: boolean) => void
}

/** Edits one model row of a supplier, leaving the supplier record and the other
 * rows untouched. */
export function SupplierModelDialog(props: SupplierModelDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const schema = useMemo(() => getSupplierModelFormSchema(t), [t])
  const form = useForm<SupplierModelFormValues>({
    resolver: zodResolver(schema),
    defaultValues: SUPPLIER_MODEL_FORM_DEFAULTS,
  })

  useEffect(() => {
    if (!props.open) return
    form.reset(
      props.model
        ? supplierModelToFormValues(props.model)
        : SUPPLIER_MODEL_FORM_DEFAULTS
    )
  }, [props.open, props.model, form])

  // A row saved before the nature list changed keeps its value until someone
  // picks another one; the note says what is stored without offering it again.
  const storedNature = props.model?.source ?? ''
  const storedNatureLabel = storedNature
    ? optionLabel(SUPPLIER_MODEL_SOURCE_ALL_OPTIONS, storedNature)
    : undefined
  const legacyNature =
    storedNature !== '' &&
    !SUPPLIER_MODEL_SOURCE_OPTIONS.some(
      (option) => option.value === storedNature
    )
      ? storedNatureLabel
      : undefined

  const save = useMutation({
    mutationFn: async (values: SupplierModelFormValues) => {
      if (!props.model?.id) throw new Error('Missing model id')
      const result = await updateSupplierModel(
        props.supplierId,
        props.model.id,
        supplierModelFormToPayload(values)
      )
      return requireServerSuccess(result).data
    },
    onSuccess: () => {
      toast.success(t('Model saved'))
      void queryClient.invalidateQueries({ queryKey: ['suppliers'] })
      props.onOpenChange(false)
    },
    onError: (err) => handleServerError(err),
  })

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Edit model')}
      description={t(
        'Saves this row only. The supplier record, the channel binding and the other rows stay as they are.'
      )}
      contentClassName='sm:max-w-2xl'
      footer={
        <>
          <Button variant='outline' onClick={() => props.onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form='supplier-model-form'
            disabled={save.isPending}
          >
            {save.isPending ? t('Saving...') : t('Save')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <form
          id='supplier-model-form'
          onSubmit={form.handleSubmit((values) => save.mutate(values))}
          className='grid grid-cols-1 gap-4 sm:grid-cols-2'
        >
          <TextFormField
            control={form.control}
            name='model_name'
            label={t('Model name')}
            placeholder='claude-opus-5'
            className='sm:col-span-2'
            required
          />
          <TextFormField
            control={form.control}
            name='variant'
            label={t('Variant')}
            placeholder={t('e.g. @AWS, overseas')}
          />
          <SelectFormField
            control={form.control}
            name='source'
            label={t('Nature')}
            options={SUPPLIER_MODEL_SOURCE_OPTIONS}
            clearable
            clearLabel='Unset'
            description={
              legacyNature
                ? t('Stored nature: {{value}}. Pick another one to replace it.', {
                    value: t(legacyNature),
                  })
                : undefined
            }
          />
          <TextFormField
            control={form.control}
            name='discount_pct'
            label={t('Discount (% of list price)')}
            placeholder='75'
            inputMode='decimal'
          />
          <TextFormField
            control={form.control}
            name='concurrency'
            label={t('Concurrency')}
            inputMode='numeric'
          />
          <TextFormField
            control={form.control}
            name='available_quantity'
            label={t('Available quantity')}
            placeholder='1000'
            inputMode='decimal'
          />
          <div className='flex items-end gap-6 sm:col-span-2'>
            <FormField
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <FormItem className='flex flex-row items-center gap-2'>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                  <FormLabel className='text-xs'>{t('Enabled')}</FormLabel>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='tested'
              render={({ field }) => (
                <FormItem className='flex flex-row items-center gap-2'>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                  <FormLabel className='text-xs'>{t('Tested')}</FormLabel>
                </FormItem>
              )}
            />
          </div>
          <TextFormField
            control={form.control}
            name='remark'
            label={t('Remarks')}
            multiline
            className='sm:col-span-2'
          />
        </form>
      </Form>
    </Dialog>
  )
}
