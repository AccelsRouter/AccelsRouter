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
import type {
  SupplierChannelView,
  SupplierModel,
  SupplierModelExportItem,
} from '../types'

type Translate = (key: string, options?: Record<string, unknown>) => string

/** Column titles of the exported model list, in the order the table shows. */
export function supplierModelCsvHeader(t: Translate): string[] {
  return [
    t('Supplier'),
    t('Model name'),
    t('Variant'),
    t('Nature'),
    t('Available quantity'),
    t('Channel'),
    t('Discount (% of list price)'),
    t('Concurrency'),
    'RPM',
    'TPM',
    t('Enabled'),
    t('Remarks'),
  ]
}

/** The discount as the percentage of list price the team types in, so a
 * spreadsheet reads it the same way the table does. */
function discountText(value: number | null): string {
  return value === null ? '' : `${value}%`
}

function channelText(id: number, name: string | undefined): string {
  if (!id) return ''
  return name ? `#${id} ${name}` : `#${id}`
}

function sourceText(source: string, t: Translate): string {
  const label = optionLabel(SUPPLIER_MODEL_SOURCE_OPTIONS, source)
  return label ? t(label) : ''
}

/** One model row as the cells under supplierModelCsvHeader. */
export function supplierModelCsvRow(
  model: SupplierModel,
  supplierName: string,
  channels: SupplierChannelView[],
  t: Translate
): string[] {
  const channel = model.channel_id
    ? channels.find((item) => item.channel_id === model.channel_id)
    : undefined
  return [
    supplierName,
    model.model_name,
    model.variant,
    sourceText(model.source, t),
    model.available_quantity === null ? '' : String(model.available_quantity),
    channelText(model.channel_id, channel?.name),
    discountText(model.discount_pct),
    model.concurrency === null ? '' : String(model.concurrency),
    model.rpm === null ? '' : String(model.rpm),
    model.tpm === null ? '' : String(model.tpm),
    model.enabled ? t('Yes') : t('No'),
    model.remark,
  ]
}

/** One row of the archive-wide export, as the cells under the same header. */
export function supplierModelExportRow(
  item: SupplierModelExportItem,
  t: Translate
): string[] {
  return [
    item.supplier_name || item.supplier_code,
    item.model_name,
    item.variant,
    sourceText(item.source, t),
    item.available_quantity === null ? '' : String(item.available_quantity),
    channelText(item.channel_id, item.channel_name),
    discountText(item.discount_pct),
    item.concurrency === null ? '' : String(item.concurrency),
    item.rpm === null ? '' : String(item.rpm),
    item.tpm === null ? '' : String(item.tpm),
    item.enabled ? t('Yes') : t('No'),
    item.remark,
  ]
}

function csvOf(rows: string[][]): string[] {
  return rows.map((cells) => toCsvLine(cells))
}

function today(): string {
  return new Date().toISOString().slice(0, 10)
}

/** Save the model list as a UTF-8 CSV named after the supplier. */
export function exportSupplierModelsCsv(options: {
  models: SupplierModel[]
  channels: SupplierChannelView[]
  supplierCode: string
  supplierName: string
  t: Translate
}): void {
  const lines = csvOf([
    supplierModelCsvHeader(options.t),
    ...options.models.map((model) =>
      supplierModelCsvRow(
        model,
        options.supplierName || options.supplierCode,
        options.channels,
        options.t
      )
    ),
  ])
  const code = options.supplierCode.trim() || 'supplier'
  downloadCsv(`${code}-models-${today()}.csv`, lines)
}

/** Save the model rows of every supplier the list filter selects, as one file
 * with the supplier of each row in its first column. */
export function exportAllSupplierModelsCsv(options: {
  rows: SupplierModelExportItem[]
  t: Translate
}): void {
  const lines = csvOf([
    supplierModelCsvHeader(options.t),
    ...options.rows.map((item) => supplierModelExportRow(item, options.t)),
  ])
  downloadCsv(`supplier-models-${today()}.csv`, lines)
}
