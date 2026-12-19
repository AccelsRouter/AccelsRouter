import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import type { OrgSelf } from '@/features/organization-console/types'

export function DistributorMonth({
  month,
}: {
  month: NonNullable<OrgSelf['month']>
}) {
  const { t } = useTranslation()
  return (
    <dl className='grid grid-cols-2 gap-3 md:grid-cols-4'>
      {[
        [t('Wholesale sales'), month.sales],
        [t('Gross margin'), month.sales - month.cost],
        [t('Commission'), month.commission],
        [t('Processing fees'), month.fees],
      ].map(([name, amount]) => (
        <div key={name} className='bg-background/70 rounded-lg border p-3'>
          <dt className='text-muted-foreground text-xs'>
            {name} · {month?.period}
          </dt>
          <dd className='mt-1 font-semibold tabular-nums'>
            {formatQuotaWithCurrency(Number(amount))}
          </dd>
        </div>
      ))}
    </dl>
  )
}
