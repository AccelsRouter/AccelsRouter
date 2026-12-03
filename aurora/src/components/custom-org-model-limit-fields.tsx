import { useTranslation } from 'react-i18next'
import { quotaFromUSD, usdFromQuota } from '@/lib/currency'
import { Input } from '@/components/ui/input'

export type OrgModelLimit = {
  daily_quota_limit?: number
  monthly_quota_limit?: number
  max_concurrency?: number
  rpm_limit?: number
  tpm_limit?: number
}

export type OrgModelLimitDraft = {
  dailyUsd: string
  monthlyUsd: string
  concurrency: string
  rpm: string
  tpm: string
}

export function emptyLimitDraft(): OrgModelLimitDraft {
  return { dailyUsd: '', monthlyUsd: '', concurrency: '', rpm: '', tpm: '' }
}

export function limitToDraft(lim?: OrgModelLimit | null): OrgModelLimitDraft {
  if (!lim) return emptyLimitDraft()
  return {
    dailyUsd:
      lim.daily_quota_limit && lim.daily_quota_limit > 0
        ? Number(usdFromQuota(lim.daily_quota_limit).toFixed(4)).toString()
        : '',
    monthlyUsd:
      lim.monthly_quota_limit && lim.monthly_quota_limit > 0
        ? Number(usdFromQuota(lim.monthly_quota_limit).toFixed(4)).toString()
        : '',
    concurrency:
      lim.max_concurrency && lim.max_concurrency > 0
        ? String(lim.max_concurrency)
        : '',
    rpm: lim.rpm_limit && lim.rpm_limit > 0 ? String(lim.rpm_limit) : '',
    tpm: lim.tpm_limit && lim.tpm_limit > 0 ? String(lim.tpm_limit) : '',
  }
}

export function draftToLimit(d: OrgModelLimitDraft): OrgModelLimit | null {
  const daily = Number(d.dailyUsd)
  const monthly = Number(d.monthlyUsd)
  const conc = Number(d.concurrency)
  const rpm = Number(d.rpm)
  const tpm = Number(d.tpm)

  const out: OrgModelLimit = {}
  if (d.dailyUsd.trim() !== '' && Number.isFinite(daily) && daily > 0) {
    out.daily_quota_limit = Math.round(quotaFromUSD(daily))
  }
  if (d.monthlyUsd.trim() !== '' && Number.isFinite(monthly) && monthly > 0) {
    out.monthly_quota_limit = Math.round(quotaFromUSD(monthly))
  }
  if (d.concurrency.trim() !== '' && Number.isFinite(conc) && conc > 0) {
    out.max_concurrency = Math.trunc(conc)
  }
  if (d.rpm.trim() !== '' && Number.isFinite(rpm) && rpm > 0) {
    out.rpm_limit = Math.trunc(rpm)
  }
  if (d.tpm.trim() !== '' && Number.isFinite(tpm) && tpm > 0) {
    out.tpm_limit = Math.trunc(tpm)
  }

  return Object.keys(out).length > 0 ? out : null
}

export function isDraftValid(d: OrgModelLimitDraft): boolean {
  const checks = [
    d.dailyUsd,
    d.monthlyUsd,
    d.concurrency,
    d.rpm,
    d.tpm,
  ]
  for (const raw of checks) {
    const trimmed = raw.trim()
    if (trimmed === '') continue
    const n = Number(trimmed)
    if (!Number.isFinite(n) || n < 0) return false
  }
  return true
}

export function formatLimitBadges(
  d: OrgModelLimitDraft,
  t: (key: string) => string
): string[] {
  const items: string[] = []
  if (d.dailyUsd.trim() !== '' && Number(d.dailyUsd) > 0) {
    items.push(`${t('Daily')}: $${d.dailyUsd.trim()}`)
  }
  if (d.monthlyUsd.trim() !== '' && Number(d.monthlyUsd) > 0) {
    items.push(`${t('Monthly')}: $${d.monthlyUsd.trim()}`)
  }
  if (d.concurrency.trim() !== '' && Number(d.concurrency) > 0) {
    items.push(`${t('Concurrency')}: ${d.concurrency.trim()}`)
  }
  if (d.rpm.trim() !== '' && Number(d.rpm) > 0) {
    items.push(`RPM: ${d.rpm.trim()}`)
  }
  if (d.tpm.trim() !== '' && Number(d.tpm) > 0) {
    items.push(`TPM: ${d.tpm.trim()}`)
  }
  return items
}

export function CustomOrgModelLimitFields(props: {
  value: OrgModelLimitDraft
  onChange: (next: OrgModelLimitDraft) => void
  cap?: OrgModelLimit
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const v = props.value
  const cap = props.cap

  const capPlaceholder = (val: number | undefined, isUsd: boolean): string => {
    if (!val || val <= 0) return t('Unlimited')
    return isUsd
      ? `≤$${Number(usdFromQuota(val).toFixed(2))}`
      : `≤${val}`
  }

  return (
    <div className='bg-muted/30 grid grid-cols-2 gap-2 rounded-md border p-2 sm:grid-cols-5'>
      <div className='flex flex-col gap-1'>
        <span className='text-muted-foreground text-[10px]'>
          {t('Daily limit (USD)')}
        </span>
        <Input
          value={v.dailyUsd}
          onChange={(e) =>
            props.onChange({ ...v, dailyUsd: e.target.value })
          }
          placeholder={capPlaceholder(cap?.daily_quota_limit, true)}
          disabled={props.disabled}
          className='h-7 text-xs tabular-nums'
        />
      </div>
      <div className='flex flex-col gap-1'>
        <span className='text-muted-foreground text-[10px]'>
          {t('Monthly limit (USD)')}
        </span>
        <Input
          value={v.monthlyUsd}
          onChange={(e) =>
            props.onChange({ ...v, monthlyUsd: e.target.value })
          }
          placeholder={capPlaceholder(cap?.monthly_quota_limit, true)}
          disabled={props.disabled}
          className='h-7 text-xs tabular-nums'
        />
      </div>
      <div className='flex flex-col gap-1'>
        <span className='text-muted-foreground text-[10px]'>
          {t('Concurrency')}
        </span>
        <Input
          value={v.concurrency}
          onChange={(e) =>
            props.onChange({ ...v, concurrency: e.target.value })
          }
          placeholder={capPlaceholder(cap?.max_concurrency, false)}
          disabled={props.disabled}
          className='h-7 text-xs tabular-nums'
        />
      </div>
      <div className='flex flex-col gap-1'>
        <span className='text-muted-foreground text-[10px]'>RPM</span>
        <Input
          value={v.rpm}
          onChange={(e) => props.onChange({ ...v, rpm: e.target.value })}
          placeholder={capPlaceholder(cap?.rpm_limit, false)}
          disabled={props.disabled}
          className='h-7 text-xs tabular-nums'
        />
      </div>
      <div className='flex flex-col gap-1'>
        <span className='text-muted-foreground text-[10px]'>TPM</span>
        <Input
          value={v.tpm}
          onChange={(e) => props.onChange({ ...v, tpm: e.target.value })}
          placeholder={capPlaceholder(cap?.tpm_limit, false)}
          disabled={props.disabled}
          className='h-7 text-xs tabular-nums'
        />
      </div>
    </div>
  )
}
