/*
What the platform owes each distributor for its direct top-up customers, and
the work finance does on it: close a month, record a payout already made,
correct an amount, or take a debt out of the distributor's wallet.
*/
import { toIntlLocale } from '@/i18n/languages'
import i18n from 'i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { Badge } from '@/components/ui/badge'
import { type SettlementItem } from './finance-api'

export function quota(value: number): string {
  return formatQuotaWithCurrency(value, { digitsLarge: 2, digitsSmall: 4 })
}

export function day(unixSec: number): string {
  return unixSec
    ? new Date(unixSec * 1000).toLocaleDateString(
        toIntlLocale(i18n.resolvedLanguage || i18n.language)
      )
    : '-'
}

export const cell = 'px-3 py-2'

export const right = 'px-3 py-2 text-right tabular-nums'

// The calendar date in the administrator’s local time zone.
export function localDate(moment: Date): string {
  const month = String(moment.getMonth() + 1).padStart(2, '0')
  const dayOfMonth = String(moment.getDate()).padStart(2, '0')
  return `${moment.getFullYear()}-${month}-${dayOfMonth}`
}

export function statusBadge(
  status: SettlementItem['status'],
  t: (key: string) => string
) {
  if (status === 'paid') return <Badge variant='secondary'>{t('Paid')}</Badge>
  if (status === 'payable') return <Badge>{t('Payable')}</Badge>
  return <Badge variant='outline'>{t('Held')}</Badge>
}
