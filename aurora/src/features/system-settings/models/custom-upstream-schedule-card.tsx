import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Clock, Play, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'
import { toIntlLocale } from '@/i18n/languages'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

type UpstreamSyncConfig = {
  enabled: boolean
  interval_hours: number
  sync_channel_models: boolean
  sync_supplier_catalog: boolean
}

type UpstreamSyncStatus = {
  running: boolean
  last_run_at: number
  next_run_at: number
  last_error: string
  vendor_sources_ok: number
  vendor_sources_total: number
  channel_prices_changed: number
  channel_models_added: number
  supplier_models_added: number
}

type SchedulePayload = {
  config: UpstreamSyncConfig
  status: UpstreamSyncStatus
}

const SCHEDULE_KEY = ['custom-upstream-schedule']

async function fetchSchedule(): Promise<SchedulePayload> {
  const res = await api.get<{ success: boolean; data?: SchedulePayload }>(
    '/api/ratio_sync/upstream_schedule'
  )
  if (!res.data.success || !res.data.data) {
    throw createServerError(res.data, 'Failed to load upstream sync schedule')
  }
  return res.data.data
}

function formatUnixTime(seconds: number, locale: string | undefined): string {
  if (!seconds) return '—'
  return new Date(seconds * 1000).toLocaleString(locale)
}

export function CustomUpstreamScheduleCard() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const queryClient = useQueryClient()

  const schedule = useQuery({
    queryKey: SCHEDULE_KEY,
    queryFn: fetchSchedule,
    refetchOnWindowFocus: false,
    refetchInterval: (query) =>
      query.state.data?.status?.running ? 3000 : false,
  })

  const [config, setConfig] = useState<UpstreamSyncConfig>({
    enabled: true,
    interval_hours: 24,
    sync_channel_models: true,
    sync_supplier_catalog: true,
  })

  useEffect(() => {
    if (schedule.data?.config) {
      setConfig(schedule.data.config)
    }
  }, [schedule.data?.config])

  const save = useMutation({
    mutationFn: async (next: UpstreamSyncConfig) => {
      const res = await api.put<{ success: boolean; data?: SchedulePayload }>(
        '/api/ratio_sync/upstream_schedule',
        next
      )
      if (!res.data.success || !res.data.data) {
        throw createServerError(res.data, t('Failed to save schedule'))
      }
      return res.data.data
    },
    onSuccess: (data) => {
      queryClient.setQueryData(SCHEDULE_KEY, data)
      toast.success(t('Periodic sync schedule saved'))
    },
    onError: (err: Error) =>
      handleServerError(err, t('Failed to save schedule')),
  })

  const runNow = useMutation({
    mutationFn: async () => {
      const res = await api.post<{ success: boolean; data?: SchedulePayload }>(
        '/api/ratio_sync/upstream_schedule/run'
      )
      if (!res.data.success || !res.data.data) {
        throw createServerError(res.data, t('Failed to run upstream sync'))
      }
      return res.data.data
    },
    onSuccess: (data) => {
      queryClient.setQueryData(SCHEDULE_KEY, data)
      void queryClient.invalidateQueries({
        queryKey: ['custom-vendor-price-catalog'],
      })
      void queryClient.invalidateQueries({
        queryKey: ['custom-vendor-price-changes'],
      })
      toast.success(
        data.status.running
          ? t('Full upstream sync started')
          : t('Full upstream sync completed')
      )
    },
    onError: (err: Error) =>
      handleServerError(err, t('Failed to run upstream sync')),
  })

  const status = schedule.data?.status

  return (
    <div className='bg-muted/20 space-y-3 rounded-lg border p-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex items-center gap-2'>
          <Clock className='text-muted-foreground h-4 w-4' />
          <h4 className='text-sm font-semibold'>
            {t('Periodic upstream model & pricing sync')}
          </h4>
        </div>
        <div className='flex items-center gap-2'>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={runNow.isPending || status?.running}
            onClick={() => runNow.mutate()}
            className='gap-1.5'
          >
            {runNow.isPending || status?.running ? (
              <RefreshCw className='h-3.5 w-3.5 animate-spin' />
            ) : (
              <Play className='h-3.5 w-3.5' />
            )}
            {runNow.isPending || status?.running
              ? t('Syncing...')
              : t('Run full sync now')}
          </Button>
          <Button
            type='button'
            size='sm'
            disabled={save.isPending || schedule.isLoading}
            onClick={() => save.mutate(config)}
          >
            {t('Save schedule')}
          </Button>
        </div>
      </div>

      <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
        <Label className='bg-background flex cursor-pointer items-center justify-between rounded-md border px-3 py-2 text-xs'>
          <span>{t('Enable periodic sync')}</span>
          <Switch
            checked={config.enabled}
            onCheckedChange={(v) =>
              setConfig((prev) => ({ ...prev, enabled: v }))
            }
          />
        </Label>

        <div className='bg-background flex items-center justify-between rounded-md border px-3 py-2 text-xs'>
          <span className='text-muted-foreground'>{t('Sync interval')}</span>
          <select
            value={config.interval_hours}
            onChange={(e) =>
              setConfig((prev) => ({
                ...prev,
                interval_hours: Number(e.target.value),
              }))
            }
            className='bg-transparent font-medium outline-none'
            aria-label={t('Sync interval')}
          >
            <option value={1}>{t('Every 1 hour')}</option>
            <option value={6}>{t('Every 6 hours')}</option>
            <option value={12}>{t('Every 12 hours')}</option>
            <option value={24}>{t('Every 24 hours')}</option>
          </select>
        </div>

        <Label className='bg-background flex cursor-pointer items-center justify-between rounded-md border px-3 py-2 text-xs'>
          <span>{t('Sync channel models')}</span>
          <Switch
            checked={config.sync_channel_models}
            onCheckedChange={(v) =>
              setConfig((prev) => ({ ...prev, sync_channel_models: v }))
            }
          />
        </Label>

        <Label className='bg-background flex cursor-pointer items-center justify-between rounded-md border px-3 py-2 text-xs'>
          <span>{t('Sync to supplier archive')}</span>
          <Switch
            checked={config.sync_supplier_catalog}
            onCheckedChange={(v) =>
              setConfig((prev) => ({ ...prev, sync_supplier_catalog: v }))
            }
          />
        </Label>
      </div>

      {status && (
        <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-xs'>
          <span>
            {t('Last run')}: {formatUnixTime(status.last_run_at, locale)}
          </span>
          <span>·</span>
          <span>
            {t('Next run')}: {formatUnixTime(status.next_run_at, locale)}
          </span>
          {status.vendor_sources_total > 0 && (
            <Badge variant='secondary' className='text-[11px]'>
              {t('Sources OK')}: {status.vendor_sources_ok}/
              {status.vendor_sources_total}
            </Badge>
          )}
          <Badge variant='outline' className='text-[11px]'>
            {t('Channel prices updated')}: {status.channel_prices_changed}
          </Badge>
          <Badge variant='outline' className='text-[11px]'>
            {t('Channel models added')}: {status.channel_models_added}
          </Badge>
          <Badge variant='outline' className='text-[11px]'>
            {t('Supplier models added')}: {status.supplier_models_added}
          </Badge>
          {status.last_error && (
            <Badge variant='destructive' className='text-[11px]'>
              {status.last_error}
            </Badge>
          )}
        </div>
      )}
    </div>
  )
}
