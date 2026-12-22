import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { Alert, AlertDescription } from '@/components/ui/alert'
import type { OrgSelf } from '@/features/organization-console/types'

export function DistributorMonth(props: {
  month: NonNullable<OrgSelf['month']>
}) {
  const { t } = useTranslation()
  return (
    <>
      {props.month.fees > 0 &&
        props.month.sales - props.month.cost < props.month.fees && (
          <Alert variant='destructive'>
            <AlertDescription>
              {t(
                'Gross margin does not cover processing fees. Estimated loss is {{amount}}.',
                {
                  amount: formatQuotaWithCurrency(
                    props.month.fees - props.month.sales + props.month.cost
                  ),
                }
              )}
            </AlertDescription>
          </Alert>
        )}
      <dl className='grid grid-cols-2 gap-3 md:grid-cols-4'>
        {[
          [t('Wholesale sales'), props.month.sales],
          [t('Gross margin'), props.month.sales - props.month.cost],
          [t('Commission'), props.month.commission],
          [t('Processing fees'), props.month.fees],
        ].map(([name, amount]) => (
          <div key={name} className='bg-background/70 rounded-lg border p-3'>
            <dt className='text-muted-foreground text-xs'>
              {name} · {props.month?.period}
            </dt>
            <dd className='mt-1 font-semibold tabular-nums'>
              {formatQuotaWithCurrency(Number(amount))}
            </dd>
          </div>
        ))}
      </dl>
    </>
  )
}
