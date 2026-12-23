import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import dayjs from '@/lib/dayjs'
import { Button } from '@/components/ui/button'
import { DatePicker } from '@/components/date-picker'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { getDistributorPeriod } from '@/features/organization-console/api'
import { DistributorMonth } from './month'
import { StatementExport } from './statement-export'

export function EarningsRange(props: { id: number; userId: number }) {
  const { t } = useTranslation()
  // The picker represents calendar dates, independent of the browser time zone.
  const [today] = useState(() =>
    dayjs(new Date(Date.now() + 8 * 3600_000).toISOString().slice(0, 10))
  )
  const [from, setFrom] = useState(() => today.startOf('month'))
  const [to, setTo] = useState(today)
  const start = from.format('YYYY-MM-DD')
  const end = to.format('YYYY-MM-DD')
  const range = useQuery({
    queryKey: [
      'distributor-period',
      props.userId,
      props.id,
      'reseller',
      start,
      end,
    ],
    queryFn: () => getDistributorPeriod(start, end),
  })
  return (
    <section className='space-y-3'>
      <div className='flex flex-wrap items-center gap-2'>
        {(
          [
            [t('Today'), today, today],
            [t('Last 7 days'), today.subtract(6, 'day'), today],
            [t('Month to date'), today.startOf('month'), today],
            [
              t('Previous month'),
              today.subtract(1, 'month').startOf('month'),
              today.startOf('month').subtract(1, 'day'),
            ],
          ] as const
        ).map(([label, first, last]) => {
          const active = from.isSame(first, 'day') && to.isSame(last, 'day')
          return (
            <Button
              key={String(label)}
              size='sm'
              aria-pressed={active}
              variant={active ? 'secondary' : 'outline'}
              onClick={() => {
                setFrom(first)
                setTo(last)
              }}
            >
              {String(label)}
            </Button>
          )
        })}
        <label className='sr-only' htmlFor='sales-from'>
          {t('Start date')}
        </label>
        <DatePicker
          id='sales-from'
          className='w-40'
          selected={from.toDate()}
          endMonth={today.toDate()}
          isDateDisabled={(d) => dayjs(d).isAfter(today, 'day')}
          onSelect={(d) => {
            if (d) {
              setFrom(dayjs(d))
              if (dayjs(d).isAfter(to, 'day')) setTo(dayjs(d))
            }
          }}
        />
        <span>–</span>
        <label className='sr-only' htmlFor='sales-to'>
          {t('End date')}
        </label>
        <DatePicker
          id='sales-to'
          className='w-40'
          selected={to.toDate()}
          endMonth={today.toDate()}
          isDateDisabled={(d) =>
            dayjs(d).isAfter(today, 'day') || dayjs(d).isBefore(from, 'day')
          }
          onSelect={(d) => {
            if (d) setTo(dayjs(d))
          }}
        />
        <span className='text-muted-foreground text-xs'>UTC+8</span>
        <StatementExport
          range={{ from: start, to: end }}
          disabled={!range.data}
        />
      </div>
      {range.isError ? (
        <ErrorState onRetry={() => void range.refetch()} />
      ) : range.data ? (
        <DistributorMonth month={range.data} />
      ) : (
        <LoadingState />
      )}
    </section>
  )
}
