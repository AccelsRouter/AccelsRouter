import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { getResellerModelUpstreams } from './api'
import type {
  Organization,
  ResellerModelCatalogItem,
  ResellerUpstreamOffer,
} from './types'

type Props = {
  org: Organization | null
  onClose: () => void
  onEdit?: (org: Organization) => void
}

function modelNatureBadges(
  item: ResellerModelCatalogItem,
  t: (key: string) => string
): string[] {
  const labels: string[] = []
  if (item.quota_type === 1) {
    labels.push(t('Per-call billing'))
  } else {
    labels.push(t('Token billing'))
  }
  if (item.is_task_plugin) {
    labels.push(t('Task plugin'))
  }
  if (item.billing_mode === 'tiered_expr') {
    labels.push(t('Tiered'))
  }
  return labels
}

function formatUpstreamLabel(o: ResellerUpstreamOffer): string {
  const parts = [o.channel_name]
  if (o.supplier_name) {
    parts.push(o.supplier_name)
  }
  if (o.discount_pct != null) {
    parts.push(`${o.discount_pct}%`)
  }
  if (o.source) {
    parts.push(o.source)
  }
  return parts.join(' · ')
}

export function ResellerModelsDetailDialog(props: Props) {
  const { t } = useTranslation()
  const org = props.org
  const [search, setSearch] = useState('')
  const [vendorFilter, setVendorFilter] = useState('ALL')

  const catalogQuery = useQuery({
    queryKey: ['admin-reseller-model-upstreams', org?.id],
    queryFn: () => getResellerModelUpstreams(org!.id),
    enabled: !!org,
  })

  const configuredModels = useMemo(() => {
    const models = catalogQuery.data?.models ?? []
    const hasExplicitAllowed = models.some((m) => m.allowed)
    if (hasExplicitAllowed) {
      return models.filter((m) => m.allowed || m.wholesale_ratio != null)
    }
    const hasBoundChannels = (catalogQuery.data?.bound_channels?.length ?? 0) > 0
    if (hasBoundChannels) {
      return models.filter(
        (m) =>
          m.wholesale_ratio != null ||
          m.upstreams.some((u) => u.bound && !u.model_missing)
      )
    }
    return models.filter((m) => m.wholesale_ratio != null)
  }, [catalogQuery.data])

  const vendorCounts = useMemo(() => {
    const counts = new Map<string, number>()
    for (const m of configuredModels) {
      const v = m.vendor || t('Other')
      counts.set(v, (counts.get(v) ?? 0) + 1)
    }
    return Array.from(counts.entries()).sort((a, b) =>
      a[0].localeCompare(b[0])
    )
  }, [configuredModels, t])

  const filteredModels = useMemo(() => {
    const q = search.trim().toLowerCase()
    return configuredModels.filter((m) => {
      const vendorName = m.vendor || t('Other')
      if (vendorFilter !== 'ALL' && vendorName !== vendorFilter) {
        return false
      }
      if (q && !m.model_name.toLowerCase().includes(q)) {
        return false
      }
      return true
    })
  }, [configuredModels, search, vendorFilter, t])

  return (
    <Dialog
      open={!!org}
      onOpenChange={(open) => {
        if (!open) {
          setSearch('')
          setVendorFilter('ALL')
          props.onClose()
        }
      }}
      title={
        org
          ? `${org.name} — ${t('Configured models')} (${configuredModels.length})`
          : t('Configured models')
      }
      contentClassName='flex max-h-[88vh] w-[95vw] max-w-4xl flex-col'
      bodyClassName='flex min-h-0 flex-1 flex-col gap-3 overflow-hidden'
      footer={
        <div className='flex w-full items-center justify-between gap-2'>
          <span className='text-muted-foreground text-xs'>
            {t('Showing {{shown}} of {{total}} models', {
              shown: filteredModels.length,
              total: configuredModels.length,
            })}
          </span>
          <div className='flex items-center gap-2'>
            {org && props.onEdit && (
              <Button
                variant='outline'
                size='sm'
                onClick={() => {
                  const target = org
                  props.onClose()
                  props.onEdit?.(target)
                }}
              >
                {t('Edit models & upstreams')}
              </Button>
            )}
            <Button size='sm' onClick={props.onClose}>
              {t('Close')}
            </Button>
          </div>
        </div>
      }
    >
      {catalogQuery.isLoading ? (
        <LoadingState message={t('Loading configured models...')} />
      ) : configuredModels.length === 0 ? (
        <EmptyState
          title={t('No models configured')}
          description={t(
            'This reseller has no restricted models or wholesale ratios yet.'
          )}
        />
      ) : (
        <>
          <div className='flex flex-col gap-2'>
            <div className='relative'>
              <Search className='text-muted-foreground absolute top-2.5 left-2.5 h-4 w-4' />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t('Search model name...')}
                className='h-9 pl-8 text-sm'
              />
            </div>
            <div className='flex flex-wrap gap-1.5'>
              <Button
                type='button'
                size='xs'
                variant={vendorFilter === 'ALL' ? 'default' : 'outline'}
                onClick={() => setVendorFilter('ALL')}
              >
                {t('All')} ({configuredModels.length})
              </Button>
              {vendorCounts.map(([vendor, count]) => (
                <Button
                  key={vendor}
                  type='button'
                  size='xs'
                  variant={vendorFilter === vendor ? 'default' : 'outline'}
                  onClick={() => setVendorFilter(vendor)}
                >
                  {vendor} ({count})
                </Button>
              ))}
            </div>
          </div>

          <div className='min-h-0 flex-1 overflow-y-auto rounded-md border'>
            {filteredModels.length === 0 ? (
              <div className='text-muted-foreground p-6 text-center text-sm'>
                {t('No matching models')}
              </div>
            ) : (
              <div className='divide-y'>
                {filteredModels.map((item) => {
                  const exclusiveUpstreams = item.upstreams
                    .filter((u) => u.bound && u.exclusive)
                    .sort((a, b) => (b.priority ?? -1) - (a.priority ?? -1))
                  const boundUpstreams =
                    exclusiveUpstreams.length > 0
                      ? exclusiveUpstreams
                      : item.upstreams
                          .filter((u) => u.bound)
                          .sort((a, b) => (b.priority ?? -1) - (a.priority ?? -1))
                  const natures = modelNatureBadges(item, t)
                  return (
                    <div
                      key={item.model_name}
                      className='flex flex-col gap-2 p-3 sm:flex-row sm:items-start sm:justify-between'
                    >
                      <div className='flex min-w-0 flex-1 flex-col gap-1.5'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          <span className='font-mono text-sm font-medium break-all'>
                            {item.model_name}
                          </span>
                          {item.vendor && (
                            <Badge variant='secondary' className='text-[11px]'>
                              {item.vendor}
                            </Badge>
                          )}
                          {natures.map((label) => (
                            <Badge
                              key={label}
                              variant='outline'
                              className='text-[11px]'
                            >
                              {label}
                            </Badge>
                          ))}
                        </div>
                        <div className='flex flex-wrap gap-1.5'>
                          {boundUpstreams.length > 0 ? (
                            boundUpstreams.map((u, idx) => (
                              <span
                                key={u.channel_id}
                                className='bg-muted/60 text-foreground inline-flex items-center gap-1.5 rounded border px-2 py-0.5 text-[11px]'
                              >
                                <span className='bg-primary/15 text-primary rounded px-1 font-semibold tabular-nums'>
                                  #{idx + 1}
                                  {u.priority != null
                                    ? ` · P${u.priority}`
                                    : ''}
                                </span>
                                {formatUpstreamLabel(u)}
                              </span>
                            ))
                          ) : (
                            <span className='text-muted-foreground text-xs'>
                              {t('No bound upstream channel')}
                            </span>
                          )}
                        </div>
                      </div>
                      <div className='flex shrink-0 items-center gap-2 sm:flex-col sm:items-end'>
                        <span className='text-muted-foreground text-[11px]'>
                          {t('Wholesale ratio')}
                        </span>
                        {item.wholesale_ratio != null &&
                        item.wholesale_ratio > 1 ? (
                          <span className='rounded bg-amber-500 px-2 py-0.5 text-xs font-semibold text-white tabular-nums'>
                            {item.wholesale_ratio
                              .toFixed(4)
                              .replace(/\.?0+$/, '')}{' '}
                            ({t('Markup +{{pct}}%', {
                              pct: Math.round((item.wholesale_ratio - 1) * 100),
                            })})
                          </span>
                        ) : (
                          <span className='rounded bg-amber-500/15 px-2 py-0.5 text-xs font-semibold text-amber-700 tabular-nums dark:text-amber-400'>
                            {item.wholesale_ratio != null
                              ? item.wholesale_ratio
                                  .toFixed(4)
                                  .replace(/\.?0+$/, '')
                              : t('Standard (1.0)')}
                          </span>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </>
      )}
    </Dialog>
  )
}
