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
/*
Upstream bill check: the admin picks the channel an upstream bills us through,
uploads the bill the upstream exported (.xlsx or CSV, one billed call per row)
and sees, per model, what the bill says beside what we recorded for that
channel over the bill's own time range. The bill's time zone is detected from
the hours its calls line up with, or pinned. Token models compare requests and
input / output / cached tokens; task models (video, image) compare requests
and cost, since a bill carries no seconds.
*/
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Download, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency, usdFromQuota } from '@/lib/currency'
import dayjs from '@/lib/dayjs'
import { formatNumber } from '@/lib/format'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Dialog } from '@/components/dialog'
import { getChannels } from '@/features/channels/api'
import {
  compareAlibabaBill,
  compareBytePlusBill,
  compareMioRouterBill,
  compareUpstreamBill,
  deleteBytePlusBillCredentials,
  deleteMioRouterBillCredentials,
  getBytePlusBillCredentials,
  getMioRouterBillCredentials,
  type UpstreamBillExpected,
  type UpstreamBillReport,
  type UpstreamBillRow,
  type UpstreamBillScope,
  type UpstreamBillSide,
} from './api'

const AUTO_ZONE = 'auto'

type BillSource = 'file' | 'byteplus' | 'alibaba' | 'miorouter'

// The last twelve billing months, newest first, as YYYY-MM.
const BILL_PERIODS = Array.from({ length: 12 }, (_, i) =>
  dayjs().subtract(i, 'month').format('YYYY-MM')
)

// Whole-hour zones a bill may be exported in, UTC-12 to UTC+14.
const ZONE_OFFSETS = Array.from({ length: 27 }, (_, i) => (i - 12) * 60)

function zoneLabel(offsetMinutes: number): string {
  const h = offsetMinutes / 60
  return h === 0 ? 'UTC' : `UTC${h > 0 ? '+' : ''}${h}`
}

/* Our figure above the bill's; red when they differ. A null on our side
means we have no such figure for the period, shown as a dash, not a zero. */
/* Our figure over the bill's, red where they differ unless the difference
is explained (a note under the pair says how). */
function Pair(props: {
  ours: number | null
  bill: number
  format?: (n: number) => string
  explained?: boolean
  note?: string
}) {
  const f = props.format ?? formatNumber
  const differs =
    props.ours !== null && props.ours !== props.bill && !props.explained
  return (
    <span
      className={`inline-flex flex-col items-end tabular-nums ${differs ? 'text-destructive' : ''}`}
    >
      <span className={props.ours === null ? 'text-muted-foreground' : ''}>
        {props.ours === null ? '-' : f(props.ours)}
      </span>
      <span className='text-muted-foreground text-[11px]'>{f(props.bill)}</span>
      {props.note && <span className='text-[11px]'>{props.note}</span>}
    </span>
  )
}

/* Alibaba's free quota per model: input and output tokens together, so
the bill may meter up to this many fewer tokens than we counted. */
const ALIBABA_FREE_QUOTA_TOKENS = 1_000_000

/* The bill's amount in USD at the given rate, with the billed figure under
it; the billed figure alone when no rate was entered. A payable amount (what
the upstream charges after coupons / credits) goes under both. */
function BillCost(props: {
  cost: number
  payable: number | null
  rate: number
  nativeUsd?: boolean
  money: (n: number) => string
}) {
  const { t } = useTranslation()
  const payable =
    props.payable !== null ? (
      <span className='text-muted-foreground text-[11px]'>
        {t('payable')} {props.money(props.payable)}
      </span>
    ) : null
  if (props.rate <= 0)
    return (
      <span className='inline-flex flex-col items-end tabular-nums'>
        <span>{props.money(props.cost)}</span>
        {payable}
      </span>
    )
  if (props.nativeUsd)
    return (
      <span className='inline-flex flex-col items-end tabular-nums'>
        <span>${props.money(props.cost / props.rate)}</span>
        {payable}
      </span>
    )
  return (
    <span className='inline-flex flex-col items-end tabular-nums'>
      <span>${props.money(props.cost / props.rate)}</span>
      <span className='text-muted-foreground text-[11px]'>
        {props.money(props.cost)}
      </span>
      {payable}
    </span>
  )
}

/* What the upstream should have billed: our usage at the prices recorded for
the channel, as one amount or a range. Red only when the bill exceeds the upper
bound by more than a cent and one percent (charging less than list price is a
discount, not an error). When the USD bill is unknown, shows a conservative
margin estimate against the upper bound underneath. */
function ExpectedCost(props: {
  expected: UpstreamBillExpected | undefined
  revenue: number
  // The bill's cost in USD, or null when no exchange rate was entered.
  billed: number | null
  money: (n: number) => string
}) {
  const { t } = useTranslation()
  const expected = props.expected
  if (!expected)
    return (
      <span
        className='text-muted-foreground'
        title={t('No upstream price is recorded for this channel and model.')}
      >
        -
      </span>
    )
  const exact = Math.abs(expected.highest - expected.lowest) < 0.00005
  const amount = exact
    ? `$${props.money(expected.lowest)}`
    : `$${props.money(expected.lowest)} ~ $${props.money(expected.highest)}`
  const overcharged =
    props.billed !== null && props.billed > expected.highest * 1.01 + 0.01
  const estimateMargin = props.revenue - expected.highest
  const notes = (expected.prices ?? []).map((price) => {
    let values: Record<string, unknown>
    try {
      values = JSON.parse(price.pricing)
    } catch {
      values = {}
    }
    const text =
      typeof values.billing_expr === 'string'
        ? values.billing_expr
        : Object.entries(values)
            .map(([key, value]) => `${key} ${String(value)}`)
            .join(', ')
    return `${dayjs(price.effective_at * 1000).format('YYYY-MM-DD HH:mm')}: ${text}`
  })
  if (expected.later_price)
    notes.push(
      t('Usage older than the first recorded price was priced at that price.')
    )
  if (expected.unpriced_requests > 0)
    notes.push(
      t('{{n}} requests fell in hours without a recorded price.', {
        n: formatNumber(expected.unpriced_requests),
      })
    )
  return (
    <span
      className='inline-flex flex-col items-end tabular-nums'
      title={notes.join('\n')}
    >
      <span className={overcharged ? 'text-destructive' : ''}>{amount}</span>
      {props.billed === null && (
        <span
          className={`text-[11px] ${estimateMargin < -0.00005 ? 'text-destructive' : 'text-muted-foreground'}`}
        >
          {t('margin')} {props.money(estimateMargin)}
        </span>
      )}
    </span>
  )
}

function isTokenRow(r: UpstreamBillRow): boolean {
  return (
    (r.ours.usage_unit === '' || r.ours.usage_unit === 'token') &&
    r.ours.tokens + r.bill.tokens > 0
  )
}

/* Whether our side carries an input / output split. Records written before
the split was tracked have only a token total (cache reads were tracked
earlier, so they alone do not prove a split); their split is unknown, not
zero. */
function hasSplit(s: UpstreamBillSide): boolean {
  return s.prompt_tokens + s.completion_tokens > 0 || s.tokens === 0
}

function splitOrNull(s: UpstreamBillSide, n: number): number | null {
  return hasSplit(s) ? n : null
}

function ComparisonTable(props: { report: UpstreamBillReport; rate: number }) {
  const { t } = useTranslation()
  const { report } = props
  const nativeUsd = props.rate <= 0 && report.bill_source === 'miorouter'
  const rate = props.rate > 0 ? props.rate : nativeUsd ? 1 : 0
  const usd = (q: number) =>
    formatQuotaWithCurrency(q, { digitsLarge: 4, digitsSmall: 6 })
  // Avoid a "-0.0000" when the difference rounds away.
  const money = (n: number) => (Math.abs(n) < 0.00005 ? 0 : n).toFixed(4)
  const totalProfit =
    rate > 0 ? usdFromQuota(report.ours.quota) - report.bill.cost / rate : 0
  return (
    <div className='border-border/60 max-h-[420px] overflow-auto rounded-md border'>
      <table className='w-full text-sm'>
        <thead className='bg-muted/40 text-muted-foreground sticky top-0 text-xs'>
          <tr>
            <th className='px-3 py-2 text-left font-medium'>{t('Model')}</th>
            <th className='px-3 py-2 text-right font-medium'>
              {t('Requests')}
            </th>
            <th className='px-3 py-2 text-right font-medium'>{t('Tokens')}</th>
            <th className='px-3 py-2 text-right font-medium'>{t('Input')}</th>
            <th className='px-3 py-2 text-right font-medium'>{t('Output')}</th>
            <th className='px-3 py-2 text-right font-medium'>
              {t('Cache read')}
            </th>
            <th className='px-3 py-2 text-right font-medium'>
              {t('Ours')} (USD)
            </th>
            <th className='px-3 py-2 text-right font-medium'>
              {t('Expected cost')} (USD)
            </th>
            <th className='px-3 py-2 text-right font-medium'>
              {t('Bill')}
              {rate > 0 ? ' (USD)' : ''}
            </th>
            {rate > 0 && (
              <th className='px-3 py-2 text-right font-medium'>
                {t('Profit')} (USD)
              </th>
            )}
          </tr>
        </thead>
        <tbody className='divide-border/60 divide-y'>
          {report.rows.map((r) => {
            const billPresent = report.bill_requests_known
              ? r.bill.requests > 0
              : r.bill.tokens +
                  r.bill.cost +
                  r.bill.usage_amount +
                  r.bill.requests >
                0
            const tokens = isTokenRow(r)
            /* Alibaba meters nothing for usage its free quota covers, so the
            bill's rows name the model with fewer tokens (or none): the gap
            is the free quota deduction, plausible up to the quota itself. */
            const freeGap =
              report.bill_source === 'alibaba' && r.bill.rows > 0 && tokens
                ? r.ours.tokens - r.bill.tokens
                : 0
            const freeOk = freeGap > 0 && freeGap <= ALIBABA_FREE_QUOTA_TOKENS
            const only =
              r.ours.requests === 0
                ? t('Only in bill')
                : !billPresent && freeGap <= 0
                  ? t('Only in ours')
                  : ''
            const diff = usdFromQuota(r.ours.quota) - r.bill.cost / rate
            return (
              <tr key={r.model} className='hover:bg-muted/30'>
                <td className='px-3 py-2 font-medium'>
                  {r.model || '-'}
                  {only && (
                    <span className='text-destructive ml-2 text-[11px]'>
                      {only}
                    </span>
                  )}
                </td>
                <td className='px-3 py-2 text-right'>
                  {report.bill_requests_known ||
                  report.bill_requests_from_usage ? (
                    <Pair ours={r.ours.requests} bill={r.bill.requests} />
                  ) : (
                    <span className='inline-flex flex-col items-end tabular-nums'>
                      <span>{formatNumber(r.ours.requests)}</span>
                      <span className='text-muted-foreground text-[11px]'>
                        -
                      </span>
                    </span>
                  )}
                </td>
                <td className='px-3 py-2 text-right'>
                  {tokens ? (
                    <Pair
                      ours={r.ours.tokens}
                      bill={r.bill.tokens}
                      explained={freeOk}
                      note={
                        freeGap > 0
                          ? t('Free quota {{n}}', { n: formatNumber(freeGap) })
                          : undefined
                      }
                    />
                  ) : (
                    <span className='text-muted-foreground'>-</span>
                  )}
                </td>
                <td className='px-3 py-2 text-right'>
                  {tokens ? (
                    <Pair
                      ours={splitOrNull(r.ours, r.ours.prompt_tokens)}
                      bill={r.bill.prompt_tokens}
                      explained={freeOk}
                    />
                  ) : (
                    <span className='text-muted-foreground'>-</span>
                  )}
                </td>
                <td className='px-3 py-2 text-right'>
                  {tokens ? (
                    <Pair
                      ours={splitOrNull(r.ours, r.ours.completion_tokens)}
                      bill={r.bill.completion_tokens}
                      explained={freeOk}
                    />
                  ) : (
                    <span className='text-muted-foreground'>-</span>
                  )}
                </td>
                <td className='px-3 py-2 text-right'>
                  {tokens ? (
                    <Pair
                      ours={splitOrNull(r.ours, r.ours.cache_read_tokens)}
                      bill={r.bill.cache_read_tokens}
                      explained={freeOk}
                    />
                  ) : (
                    <span className='text-muted-foreground'>-</span>
                  )}
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {usd(r.ours.quota)}
                </td>
                <td className='px-3 py-2 text-right'>
                  <ExpectedCost
                    expected={r.expected}
                    revenue={usdFromQuota(r.ours.quota)}
                    billed={rate > 0 ? r.bill.cost / rate : null}
                    money={money}
                  />
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  <BillCost
                    cost={r.bill.cost}
                    payable={report.bill_payable_known ? r.bill.payable : null}
                    rate={rate}
                    nativeUsd={nativeUsd}
                    money={money}
                  />
                </td>
                {rate > 0 && (
                  <td
                    className={`px-3 py-2 text-right tabular-nums ${
                      diff < -0.00005
                        ? 'text-destructive'
                        : diff > 0.00005
                          ? 'text-emerald-600 dark:text-emerald-400'
                          : ''
                    }`}
                  >
                    {diff > 0.00005 ? '+' : ''}
                    {money(diff)}
                  </td>
                )}
              </tr>
            )
          })}
        </tbody>
        <tfoot className='bg-background sticky bottom-0 border-t text-xs font-medium'>
          <tr>
            <td className='px-3 py-2'>{t('Total')}</td>
            <td className='px-3 py-2 text-right'>
              <Pair ours={report.ours.requests} bill={report.bill.requests} />
            </td>
            <td className='px-3 py-2 text-right'>
              <Pair ours={report.ours.tokens} bill={report.bill.tokens} />
            </td>
            <td className='px-3 py-2 text-right'>
              <Pair
                ours={splitOrNull(report.ours, report.ours.prompt_tokens)}
                bill={report.bill.prompt_tokens}
              />
            </td>
            <td className='px-3 py-2 text-right'>
              <Pair
                ours={splitOrNull(report.ours, report.ours.completion_tokens)}
                bill={report.bill.completion_tokens}
              />
            </td>
            <td className='px-3 py-2 text-right'>
              <Pair
                ours={splitOrNull(report.ours, report.ours.cache_read_tokens)}
                bill={report.bill.cache_read_tokens}
              />
            </td>
            <td className='px-3 py-2 text-right tabular-nums'>
              {usd(report.ours.quota)}
            </td>
            <td className='px-3 py-2 text-right'>
              <ExpectedCost
                expected={report.expected}
                revenue={usdFromQuota(report.ours.quota)}
                billed={rate > 0 ? report.bill.cost / rate : null}
                money={money}
              />
            </td>
            <td className='px-3 py-2 text-right tabular-nums'>
              <BillCost
                cost={report.bill.cost}
                payable={report.bill_payable_known ? report.bill.payable : null}
                rate={rate}
                nativeUsd={nativeUsd}
                money={money}
              />
            </td>
            {rate > 0 && (
              <td
                className={`px-3 py-2 text-right tabular-nums ${
                  totalProfit < -0.00005
                    ? 'text-destructive'
                    : totalProfit > 0.00005
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : ''
                }`}
              >
                {totalProfit > 0.00005 ? '+' : ''}
                {money(totalProfit)}
              </td>
            )}
          </tr>
        </tfoot>
      </table>
    </div>
  )
}

function downloadComparison(report: UpstreamBillReport, rate: number) {
  const esc = (v: string | number) => {
    const s = String(v)
    return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [
    [
      'Model',
      'Our requests',
      'Bill requests',
      'Our tokens',
      'Bill tokens',
      'Our input tokens',
      'Bill input tokens',
      'Our output tokens',
      'Bill output tokens',
      'Our cache read tokens',
      'Bill cache read tokens',
      'Ours (USD)',
      'Expected cost low (USD)',
      'Expected cost high (USD)',
      'Bill cost',
      ...(rate > 0 ? ['Bill (USD)'] : []),
      ...(report.bill_payable_known ? ['Bill payable'] : []),
    ].join(','),
    ...report.rows.map((r) =>
      [
        r.model,
        r.ours.requests,
        r.bill.requests,
        r.ours.tokens,
        r.bill.tokens,
        hasSplit(r.ours) ? r.ours.prompt_tokens : '',
        r.bill.prompt_tokens,
        hasSplit(r.ours) ? r.ours.completion_tokens : '',
        r.bill.completion_tokens,
        hasSplit(r.ours) ? r.ours.cache_read_tokens : '',
        r.bill.cache_read_tokens,
        usdFromQuota(r.ours.quota).toFixed(6),
        r.expected ? r.expected.lowest.toFixed(6) : '',
        r.expected ? r.expected.highest.toFixed(6) : '',
        r.bill.cost.toFixed(6),
        ...(rate > 0 ? [(r.bill.cost / rate).toFixed(6)] : []),
        ...(report.bill_payable_known ? [r.bill.payable.toFixed(6)] : []),
      ]
        .map(esc)
        .join(',')
    ),
  ]
  const blob = new Blob([`\uFEFF${lines.join('\n')}`], {
    type: 'text/csv;charset=utf-8',
  })
  const url = window.URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `upstream_bill_${report.channel}_${report.from}_${report.to}.csv`
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.URL.revokeObjectURL(url)
}

export function UpstreamBillDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const [source, setSource] = useState<BillSource>('file')
  const [period, setPeriod] = useState(BILL_PERIODS[0])
  const [scope, setScope] = useState<UpstreamBillScope>('channel_key')
  const queryClient = useQueryClient()
  const [channelId, setChannelId] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [zone, setZone] = useState(AUTO_ZONE)
  const [rateText, setRateText] = useState('')
  const [bpAccessKey, setBpAccessKey] = useState('')
  const [bpSecretKey, setBpSecretKey] = useState('')
  const [bpSaveCreds, setBpSaveCreds] = useState(false)
  const [mioAccountKey, setMioAccountKey] = useState('')
  const [mioApiKeyName, setMioApiKeyName] = useState('')
  const [mioSaveCreds, setMioSaveCreds] = useState(false)
  const [report, setReport] = useState<UpstreamBillReport | null>(null)
  // What each bill source compares, as the dialog's description.
  const descriptions: Record<BillSource, string> = {
    file: t(
      "Compare an upstream's exported bill (.xlsx, CSV, or a .zip of CSV files such as the per-task usage export of Baidu's model service; one call per row) with what this channel recorded, per model. Other channels with the same address and key are on the same upstream account and are compared together."
    ),
    byteplus: t(
      'Pull one month of the BytePlus split bill over its billing API (5-minute settlement windows; request counts come from its usage statistics) and compare it with what this channel recorded, per model. Model versions (-YYMMDD) are folded into the product the bill names; cached input counts as input on both sides.'
    ),
    alibaba: t(
      'Pull one month of the Model Studio bill over the Alibaba Cloud billing API (one row per model, API key and day, no per-call counts) and compare it with what this channel recorded, per model. Dated snapshots (-YYYY-MM-DD) and -latest fold into the model the bill names; cached input counts as input on both sides. The bill is cut in UTC+8 unless another zone is pinned.'
    ),
    miorouter: t(
      'Pull one month of per-request history over the MioRouter Account API (read-only Account API key, never a model key) and compare it with what this channel recorded, per model. Channel model_mapping, mtree/ prefixes, and Flashvsr casing are normalized before matching. Timestamps are UTC.'
    ),
  }

  const channels = useQuery({
    queryKey: ['reconciliation-bill-channels'],
    queryFn: () => getChannels({ p: 1, page_size: 1000 }),
    enabled: props.open,
  })
  const channelOptions = useMemo(
    () =>
      [...(channels.data?.data?.items ?? [])].sort((a, b) =>
        a.name.localeCompare(b.name)
      ),
    [channels.data]
  )

  const savedBpCreds = useQuery({
    queryKey: ['byteplus-bill-creds', Number(channelId)],
    queryFn: () => getBytePlusBillCredentials(Number(channelId)),
    enabled: props.open && source === 'byteplus' && Number(channelId) > 0,
  })
  const clearBpCreds = useMutation({
    mutationFn: () => deleteBytePlusBillCredentials(Number(channelId)),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['byteplus-bill-creds', Number(channelId)],
      })
    },
  })

  const savedMioCreds = useQuery({
    queryKey: ['miorouter-bill-creds', Number(channelId)],
    queryFn: () => getMioRouterBillCredentials(Number(channelId)),
    enabled: props.open && source === 'miorouter' && Number(channelId) > 0,
  })
  const clearMioCreds = useMutation({
    mutationFn: () => deleteMioRouterBillCredentials(Number(channelId)),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['miorouter-bill-creds', Number(channelId)],
      })
    },
  })

  const mutation = useMutation({
    mutationFn: () => {
      const billZone = zone === AUTO_ZONE ? undefined : Number(zone)
      if (source === 'byteplus')
        return compareBytePlusBill(Number(channelId), period, scope, billZone, {
          accessKey: bpAccessKey,
          secretKey: bpSecretKey,
          saveCredentials: bpSaveCreds,
        })
      if (source === 'alibaba')
        return compareAlibabaBill(Number(channelId), period, scope, billZone)
      if (source === 'miorouter')
        return compareMioRouterBill(Number(channelId), period, 0, {
          accountApiKey: mioAccountKey,
          apiKeyName: mioApiKeyName,
          saveCredentials: mioSaveCreds,
        })
      return compareUpstreamBill(Number(channelId), file as File, billZone)
    },
    onSuccess: (data) => {
      setReport(data)
      if (
        source === 'byteplus' &&
        bpSaveCreds &&
        bpAccessKey.trim() &&
        bpSecretKey.trim()
      ) {
        setBpAccessKey('')
        setBpSecretKey('')
        queryClient.invalidateQueries({
          queryKey: ['byteplus-bill-creds', Number(channelId)],
        })
      }
      if (
        source === 'miorouter' &&
        mioSaveCreds &&
        (mioAccountKey.trim() || mioApiKeyName.trim())
      ) {
        setMioAccountKey('')
        setMioApiKeyName('')
        queryClient.invalidateQueries({
          queryKey: ['miorouter-bill-creds', Number(channelId)],
        })
      }
    },
  })

  const rate = Number(rateText) > 0 ? Number(rateText) : 0
  const busy =
    mutation.isPending || clearBpCreds.isPending || clearMioCreds.isPending
  function resetBillInputs() {
    setBpAccessKey('')
    setBpSecretKey('')
    setBpSaveCreds(false)
    setMioAccountKey('')
    setMioApiKeyName('')
    setMioSaveCreds(false)
    setZone(AUTO_ZONE)
    setRateText('')
    setReport(null)
    setFile(null)
    mutation.reset()
  }
  const canCompare =
    (source !== 'file' || Boolean(file)) && Number(channelId) > 0 && !busy

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      contentClassName='sm:max-w-5xl'
      bodyClassName='space-y-4'
      title={t('Upstream bill')}
      description={descriptions[source]}
      footer={
        <>
          {report && (
            <Button
              variant='outline'
              className='gap-1.5'
              onClick={() => downloadComparison(report, rate)}
            >
              <Download className='h-3.5 w-3.5' />
              {t('Export comparison')}
            </Button>
          )}
          <Button disabled={!canCompare} onClick={() => mutation.mutate()}>
            {mutation.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {mutation.isPending ? t('Comparing...') : t('Compare')}
          </Button>
        </>
      }
    >
      <FieldGroup className='grid gap-3 sm:grid-cols-2'>
        <Field>
          <FieldLabel htmlFor='upstream-bill-source'>
            {t('Bill source')}
          </FieldLabel>
          <NativeSelect
            id='upstream-bill-source'
            value={source}
            disabled={busy}
            onChange={(e) => {
              resetBillInputs()
              setChannelId('')
              setSource(e.target.value as BillSource)
            }}
          >
            <NativeSelectOption value='file'>
              {t('Exported file (.xlsx / CSV)')}
            </NativeSelectOption>
            <NativeSelectOption value='byteplus'>
              {t('BytePlus billing API')}
            </NativeSelectOption>
            <NativeSelectOption value='alibaba'>
              {t('Alibaba Cloud Model Studio billing API')}
            </NativeSelectOption>
            <NativeSelectOption value='miorouter'>
              {t('MioRouter Account API')}
            </NativeSelectOption>
          </NativeSelect>
        </Field>
        <Field>
          <FieldLabel htmlFor='upstream-bill-channel'>
            {t('Channel')}
          </FieldLabel>
          <NativeSelect
            id='upstream-bill-channel'
            value={channelId}
            disabled={busy}
            onChange={(e) => {
              resetBillInputs()
              setChannelId(e.target.value)
            }}
          >
            <NativeSelectOption value=''>
              {channels.isLoading ? t('Loading...') : t('Select a channel')}
            </NativeSelectOption>
            {channelOptions.map((c) => (
              <NativeSelectOption key={c.id} value={String(c.id)}>
                {c.name} (#{c.id})
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
        {source !== 'file' ? (
          <>
            <Field>
              <FieldLabel htmlFor='upstream-bill-period'>
                {t('Billing month')}
              </FieldLabel>
              <NativeSelect
                id='upstream-bill-period'
                value={period}
                onChange={(e) => setPeriod(e.target.value)}
              >
                {BILL_PERIODS.map((p) => (
                  <NativeSelectOption key={p} value={p}>
                    {p}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Field>
            {source !== 'miorouter' && (
              <Field>
                <FieldLabel htmlFor='upstream-bill-scope'>
                  {t('Bill scope')}
                </FieldLabel>
                <NativeSelect
                  id='upstream-bill-scope'
                  value={scope}
                  onChange={(e) =>
                    setScope(e.target.value as UpstreamBillScope)
                  }
                >
                  <NativeSelectOption value='channel_key'>
                    {t("This channel's API key only")}
                  </NativeSelectOption>
                  <NativeSelectOption value='account'>
                    {source === 'alibaba'
                      ? t('Whole Alibaba Cloud account')
                      : t('Whole BytePlus account')}
                  </NativeSelectOption>
                </NativeSelect>
              </Field>
            )}
            {source === 'miorouter' && Number(channelId) > 0 && (
              <div className='border-border/60 bg-muted/20 flex flex-col gap-2.5 rounded-md border p-3 sm:col-span-2'>
                <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
                  <span className='font-medium'>
                    {t('MioRouter Account API Key (read-only)')}
                  </span>
                  {savedMioCreds.data?.configured ? (
                    <div className='flex items-center gap-2'>
                      <span className='text-muted-foreground font-mono'>
                        {t('Saved for this channel')}:{' '}
                        {savedMioCreds.data.key_hint}
                      </span>
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        className='h-6 px-2 text-xs'
                        disabled={busy}
                        onClick={() => clearMioCreds.mutate()}
                      >
                        {t('Clear')}
                      </Button>
                    </div>
                  ) : (
                    <span className='text-muted-foreground'>
                      {t('Create under API Keys → Account API Keys')}
                    </span>
                  )}
                </div>
                <div className='grid gap-2 sm:grid-cols-2'>
                  <Input
                    type='password'
                    value={mioAccountKey}
                    onChange={(e) => setMioAccountKey(e.target.value)}
                    placeholder={t('Account API Key')}
                    className='h-8 font-mono text-xs'
                  />
                  <Input
                    value={mioApiKeyName}
                    onChange={(e) => setMioApiKeyName(e.target.value)}
                    placeholder={
                      savedMioCreds.data?.api_key_name
                        ? `${t('Saved')}: ${savedMioCreds.data.api_key_name}`
                        : t('Model API key name (optional, e.g. Dev)')
                    }
                    className='h-8 text-xs'
                  />
                </div>
                <p className='text-muted-foreground text-[11px]'>
                  {t(
                    'Optional: filter by MioRouter api_key_name (comma-separated for multiple) to match this environment only.'
                  )}
                </p>
                <label className='text-muted-foreground flex items-center gap-2 text-xs'>
                  <Checkbox
                    checked={mioSaveCreds}
                    onCheckedChange={(v) => setMioSaveCreds(Boolean(v))}
                  />
                  {t('Save credentials for this channel')}
                </label>
              </div>
            )}
            {source === 'byteplus' && Number(channelId) > 0 && (
              <div className='border-border/60 bg-muted/20 flex flex-col gap-2.5 rounded-md border p-3 sm:col-span-2'>
                <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
                  <span className='font-medium'>
                    {t('Channel BytePlus AK/SK (optional)')}
                  </span>
                  {savedBpCreds.data?.configured ? (
                    <div className='flex items-center gap-2'>
                      <span className='text-muted-foreground font-mono'>
                        {t('Saved for this channel')}:{' '}
                        {savedBpCreds.data.access_key}
                      </span>
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        className='h-6 px-2 text-xs'
                        disabled={busy}
                        onClick={() => clearBpCreds.mutate()}
                      >
                        {t('Clear')}
                      </Button>
                    </div>
                  ) : (
                    <span className='text-muted-foreground'>
                      {t('Leave blank to use global BytePlus credentials')}
                    </span>
                  )}
                </div>
                <div className='grid gap-2 sm:grid-cols-2'>
                  <Input
                    value={bpAccessKey}
                    onChange={(e) => setBpAccessKey(e.target.value)}
                    placeholder={t('Access Key ID')}
                    className='h-8 font-mono text-xs'
                  />
                  <Input
                    type='password'
                    value={bpSecretKey}
                    onChange={(e) => setBpSecretKey(e.target.value)}
                    placeholder={t('Secret Access Key')}
                    className='h-8 font-mono text-xs'
                  />
                </div>
                <label className='text-muted-foreground flex items-center gap-2 text-xs'>
                  <Checkbox
                    checked={bpSaveCreds}
                    onCheckedChange={(v) => setBpSaveCreds(Boolean(v))}
                  />
                  {t('Save credentials for this channel')}
                </label>
              </div>
            )}
          </>
        ) : (
          <Field>
            <FieldLabel htmlFor='upstream-bill-file'>
              {t('Bill file')}
            </FieldLabel>
            <Input
              id='upstream-bill-file'
              type='file'
              key={channelId}
              accept='.xlsx,.csv,.zip,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,text/csv,application/zip'
              onChange={(e) => setFile(e.target.files?.[0] ?? null)}
            />
          </Field>
        )}
        <Field>
          <FieldLabel htmlFor='upstream-bill-zone'>
            {t('Bill time zone')}
          </FieldLabel>
          <NativeSelect
            id='upstream-bill-zone'
            disabled={source === 'miorouter'}
            value={source === 'miorouter' ? '0' : zone}
            onChange={(e) => setZone(e.target.value)}
          >
            <NativeSelectOption value={AUTO_ZONE}>
              {t('Detect automatically')}
            </NativeSelectOption>
            {ZONE_OFFSETS.map((off) => (
              <NativeSelectOption key={off} value={String(off)}>
                {zoneLabel(off)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
        <Field>
          <FieldLabel htmlFor='upstream-bill-rate'>
            {t('Exchange rate')}
          </FieldLabel>
          <Input
            id='upstream-bill-rate'
            inputMode='decimal'
            placeholder={t('Bill currency per USD, optional')}
            value={rateText}
            onChange={(e) => setRateText(e.target.value)}
          />
        </Field>
      </FieldGroup>

      {mutation.error && (
        <Alert variant='destructive'>
          <AlertTriangle />
          <AlertTitle>{t('The bill could not be compared')}</AlertTitle>
          <AlertDescription className='whitespace-pre-wrap'>
            {mutation.error.message}
          </AlertDescription>
        </Alert>
      )}

      {report && (
        <div className='space-y-2'>
          <p className='text-muted-foreground text-xs'>
            {[report.channel, ...(report.also_channels ?? [])].join(' + ')} ·{' '}
            {dayjs(report.from * 1000).format('YYYY-MM-DD HH:mm')} ~{' '}
            {dayjs((report.to + 3600) * 1000).format('YYYY-MM-DD HH:mm')} ·{' '}
            {zoneLabel(report.offset_minutes)}{' '}
            {report.offset_detected ? t('(detected)') : t('(pinned)')} ·{' '}
            {report.bill_scope === 'channel_key' &&
              t('bill filtered to {{keys}}', {
                keys: (report.bill_split_items ?? []).join(', '),
              }) + ' · '}
            {report.bill_scope === 'account' && t('whole account bill') + ' · '}
            {report.bill_requests_known &&
              t(
                '{{matched}} of {{total}} bill requests fell in an hour we recorded',
                {
                  matched: formatNumber(report.matched_requests),
                  total: formatNumber(report.bill.requests),
                }
              )}
            {!report.bill_requests_known &&
              report.bill_source !== 'alibaba' &&
              t(
                '{{matched}} bill settlement windows fell in an hour we recorded',
                { matched: formatNumber(report.matched_requests) }
              )}
            {report.bill_source === 'alibaba' &&
              t(
                '{{matched}} bill rows (model and day) fell on a day we recorded',
                {
                  matched: formatNumber(report.matched_requests),
                }
              )}
          </p>
          <p className='text-muted-foreground text-xs'>
            {t(
              "Each cell shows our figure above the bill's; red where they differ. Task models compare requests and cost only."
            )}{' '}
            {t(
              'Expected cost is our usage at the prices recorded daily for this channel (a range when a price depends on what the hourly usage does not keep); red only when the bill exceeds it. Profit is Ours minus Bill.'
            )}
            {!hasSplit(report.ours) &&
              ' ' +
                t(
                  'Our records for this period carry no input / output split; compare the token totals.'
                )}
            {report.bill_payable_known &&
              report.bill_source !== 'alibaba' &&
              ' ' +
                t(
                  'The bill column is the amount billed after the contract discount; "payable" is what was charged after coupons and free credit, tax included.'
                )}
            {report.bill_requests_from_usage &&
              ' ' +
                t(
                  'Bill request counts come from the BytePlus usage statistics (5 to 30 minutes behind the calls), for the days the bill covers.'
                )}
            {report.usage_error && (
              <span className='text-destructive'>
                {' '}
                {t('Request counts unavailable: {{error}}', {
                  error: report.usage_error,
                })}
              </span>
            )}
            {report.bill_source === 'alibaba' &&
              ' ' +
                t(
                  'The bill column is the list price less the contract discount; "payable" is what was charged after coupons and free quota, before tax.'
                ) +
                ' ' +
                t(
                  'Usage the free quota covers is not metered in the bill: the shortfall against our count is shown as the free quota deduction, normally up to 1,000,000 tokens per model.'
                )}
          </p>
          <ComparisonTable report={report} rate={rate} />
        </div>
      )}
    </Dialog>
  )
}
