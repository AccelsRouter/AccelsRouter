import { toIntlLocale } from '@/i18n/languages'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import { Button } from '@/components/ui/button'
import { Pagination } from '@/components/ui/pagination'

export function StatementPager(props: {
  data?: { page: number; page_size: number; total: number }
  busy: boolean
  onPage: (page: number) => void
}) {
  const { t, i18n } = useTranslation()
  const data = props.data
  if (!data || data.page_size <= 0 || data.total <= data.page_size) return null
  const pages = Math.ceil(data.total / data.page_size)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <Pagination className='items-center gap-3 py-2'>
      <Button
        size='sm'
        variant='outline'
        disabled={props.busy || data.page <= 1}
        onClick={() => props.onPage(data.page - 1)}
      >
        {t('Previous')}
      </Button>
      <span
        className='text-muted-foreground text-xs tabular-nums'
        aria-live='polite'
      >
        {formatNumber(data.page, locale)} / {formatNumber(pages, locale)} ·{' '}
        {formatNumber(data.total, locale)}
      </span>
      <Button
        size='sm'
        variant='outline'
        disabled={props.busy || data.page >= pages}
        onClick={() => props.onPage(data.page + 1)}
      >
        {t('Next')}
      </Button>
    </Pagination>
  )
}
