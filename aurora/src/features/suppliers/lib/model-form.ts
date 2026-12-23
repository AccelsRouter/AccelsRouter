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
import { z } from 'zod'
import type { TFunction } from 'i18next'
import type { SupplierModel, SupplierModelPayload } from '../types'
import { numberText, optionalNumber, textNumber } from './supplier-form'

/** One model row edited on its own: the same fields as a row of the supplier
 * form, without the id and the channel binding the row keeps. */
export function getSupplierModelFormSchema(t: TFunction) {
  return z.object({
    model_name: z.string().trim().min(1, t('Model name is required')).max(128),
    variant: z.string().max(64),
    source: z.string(),
    discount_pct: optionalNumber(t, {}),
    concurrency: optionalNumber(t, { integer: true }),
    available_quantity: optionalNumber(t, {}),
    enabled: z.boolean(),
    tested: z.boolean(),
    remark: z.string().max(255),
  })
}

export type SupplierModelFormValues = z.infer<
  ReturnType<typeof getSupplierModelFormSchema>
>

export const SUPPLIER_MODEL_FORM_DEFAULTS: SupplierModelFormValues = {
  model_name: '',
  variant: '',
  source: '',
  discount_pct: '',
  concurrency: '',
  available_quantity: '',
  enabled: true,
  tested: false,
  remark: '',
}

export function supplierModelToFormValues(
  model: SupplierModel
): SupplierModelFormValues {
  return {
    model_name: model.model_name,
    variant: model.variant,
    source: model.source,
    discount_pct: numberText(model.discount_pct),
    concurrency: numberText(model.concurrency),
    available_quantity: numberText(model.available_quantity),
    enabled: model.enabled,
    tested: model.tested === true,
    remark: model.remark,
  }
}

export function supplierModelFormToPayload(
  values: SupplierModelFormValues
): SupplierModelPayload {
  return {
    model_name: values.model_name.trim(),
    variant: values.variant.trim(),
    source: values.source,
    discount_pct: textNumber(values.discount_pct),
    concurrency: textNumber(values.concurrency),
    available_quantity: textNumber(values.available_quantity),
    enabled: values.enabled,
    tested: values.tested,
    remark: values.remark.trim(),
  }
}
