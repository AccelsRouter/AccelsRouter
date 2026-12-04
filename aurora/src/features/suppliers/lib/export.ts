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
import { downloadCsv, toCsvLine } from '@/lib/csv'
import { SUPPLIER_MODEL_SOURCE_OPTIONS, optionLabel } from '../constants'
import type { SupplierChannelView, SupplierModel } from '../types'

type Translate = (key: string, options?: Record<string, unknown>) => string

/** Column titles of the exported model list, in the order the table shows. */
export function supplierModelCsvHeader(t: Translate): string[] {
  return [
    t('Model name'),
    t('Variant'),
    t('Nature'),
    t('Available quantity'),
    t('Official key'),
    t('Channel'),
    t('Discount (% of list price)'),
    t('Concurrency'),
    'RPM',
    'TPM',
    t('Enabled'),
    t('Remarks'),
  ]
}

/** One model row as the cells under supplierModelCsvHeader. Numbers stay
 * unformatted so spreadsheet apps keep them numeric. */
export function supplierModelCsvRow(
  model: SupplierModel,
  channels: SupplierChannelView[],
  t: Translate
): string[] {
  const channel = model.channel_id
    ? channels.find((item) => item.channel_id === model.channel_id)
    : undefined
  const channelText = model.channel_id
    ? channel?.name
      ? `#${model.channel_id} ${channel.name}`
      : `#${model.channel_id}`
    : ''
  const sourceLabel = optionLabel(SUPPLIER_MODEL_SOURCE_OPTIONS, model.source)
  return [
    model.model_name,
    model.variant,
    sourceLabel ? t(sourceLabel) : '',
    model.available_quantity === null ? '' : String(model.available_quantity),
    model.official_key ? t('Yes') : t('No'),
    channelText,
    model.discount_pct === null ? '' : String(model.discount_pct),
    model.concurrency === null ? '' : String(model.concurrency),
    model.rpm === null ? '' : String(model.rpm),
    model.tpm === null ? '' : String(model.tpm),
    model.enabled ? t('Yes') : t('No'),
    model.remark,
  ]
}

/** Save the model list as a UTF-8 CSV named after the supplier. */
export function exportSupplierModelsCsv(options: {
  models: SupplierModel[]
  channels: SupplierChannelView[]
  supplierCode: string
  t: Translate
}): void {
  const lines = [
    toCsvLine(supplierModelCsvHeader(options.t)),
    ...options.models.map((model) =>
      toCsvLine(supplierModelCsvRow(model, options.channels, options.t))
    ),
  ]
  const stamp = new Date().toISOString().slice(0, 10)
  const code = options.supplierCode.trim() || 'supplier'
  downloadCsv(`${code}-models-${stamp}.csv`, lines)
}
