import { useState, useMemo } from 'react'
import { Link } from '@tanstack/react-router'
import { Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatNumber, formatPercent } from '@/lib/format'
import { ratioForModel } from '@/lib/wholesale-ratio'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { OrgSelf } from '@/features/organization-console/types'
import { usePricingData } from '@/features/pricing/hooks'

export function PurchasePricing(props: { self: OrgSelf }) {
  const { t } = useTranslation()
  const [wholesaleSearch, setWholesaleSearch] = useState('')
  const [wholesaleVendor, setWholesaleVendor] = useState('ALL')
  const pricing = usePricingData()

  const wholesaleItems = useMemo(() => {
    const rates = props.self.wholesale_ratios ?? {}
    const vendorMap = new Map(
      pricing.models.map((m) => [
        m.model_name.toLowerCase(),
        m.vendor_name || t('Other'),
      ])
    )
    return (props.self.catalog ?? [])
      .map((model) => ({
        model,
        ratio: ratioForModel(model, rates),
        vendor: vendorMap.get(model.toLowerCase()) || t('Other'),
      }))
      .sort((a, b) => a.model.localeCompare(b.model))
  }, [props.self.wholesale_ratios, props.self.catalog, pricing.models, t])
  const wholesaleByVendor = useMemo(() => {
    const counts = new Map<string, number>()
    for (const item of wholesaleItems) {
      counts.set(item.vendor, (counts.get(item.vendor) ?? 0) + 1)
    }
    return Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
  }, [wholesaleItems])

  const filteredWholesale = useMemo(() => {
    const q = wholesaleSearch.trim().toLowerCase()
    return wholesaleItems.filter((item) => {
      if (wholesaleVendor !== 'ALL' && item.vendor !== wholesaleVendor)
        return false
      if (q && !item.model.toLowerCase().includes(q)) return false
      return true
    })
  }, [wholesaleItems, wholesaleSearch, wholesaleVendor])

  return (
    <section className='space-y-4'>
      <header className='flex flex-wrap items-center justify-between gap-3'>
        <h2 className='font-semibold'>
          {t('Per-model wholesale')} · {formatNumber(filteredWholesale.length)}
        </h2>
        <Button
          variant='outline'
          render={
            <Link
              to='/organization'
              search={{ view: 'reseller', tab: 'customers' }}
            />
          }
        >
          {t('Customer management')}
        </Button>
      </header>
      <div className='flex flex-col gap-2'>
        <div className='relative'>
          <Search className='text-muted-foreground absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2' />
          <Input
            aria-label={t('Search models')}
            value={wholesaleSearch}
            onChange={(e) => setWholesaleSearch(e.target.value)}
            placeholder={t('Search models...')}
            className='h-8 pl-8 text-xs'
          />
        </div>
        <div className='flex flex-wrap gap-1.5'>
          <Button
            type='button'
            size='xs'
            variant={wholesaleVendor === 'ALL' ? 'default' : 'outline'}
            onClick={() => setWholesaleVendor('ALL')}
          >
            {t('All')} ({formatNumber(wholesaleItems.length)})
          </Button>
          {wholesaleByVendor.map(([vendor, count]) => (
            <Button
              key={vendor}
              type='button'
              size='xs'
              variant={wholesaleVendor === vendor ? 'default' : 'outline'}
              onClick={() => setWholesaleVendor(vendor)}
            >
              {vendor} ({formatNumber(count)})
            </Button>
          ))}
        </div>
      </div>
      <div className='max-h-[55dvh] overflow-auto rounded-md border'>
        <div className='divide-y'>
          {filteredWholesale.map((item) => (
            <div
              key={item.model}
              className='flex items-center justify-between gap-3 px-3 py-2'
            >
              <div className='flex min-w-0 items-center gap-2'>
                <span className='font-mono text-xs font-medium break-all sm:text-sm'>
                  {item.model}
                </span>
                <Badge variant='secondary' className='shrink-0 text-[10px]'>
                  {item.vendor}
                </Badge>
              </div>
              <span
                className={`shrink-0 rounded px-2 py-0.5 text-xs font-semibold tabular-nums ${
                  item.ratio > 1
                    ? 'bg-amber-500 text-white'
                    : 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                }`}
              >
                {formatPercent(item.ratio * 100)}
              </span>
            </div>
          ))}
        </div>
      </div>
      {!filteredWholesale.length && (
        <p className='text-muted-foreground text-sm'>{t('No models found')}</p>
      )}
    </section>
  )
}
