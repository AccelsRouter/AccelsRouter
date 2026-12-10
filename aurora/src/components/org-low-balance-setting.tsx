import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Bell, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  formatQuotaWithCurrency,
  quotaFromUSD,
  usdFromQuota,
} from '@/lib/currency'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Dialog } from '@/components/dialog'
import {
  updateMyOrgLowBalanceThreshold,
  updateMyResellerLowBalanceThreshold,
} from '@/features/organization-console/api'

type Mode = 'default' | 'custom' | 'off'

export function OrgLowBalanceSetting(props: {
  scope: 'org' | 'reseller'
  threshold: number
  effectiveThreshold: number
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [mode, setMode] = useState<Mode>('default')
  const [usdInput, setUsdInput] = useState('')

  const openDialog = () => {
    if (props.threshold < 0) {
      setMode('off')
      setUsdInput('')
    } else if (props.threshold > 0) {
      setMode('custom')
      setUsdInput(String(Number(usdFromQuota(props.threshold).toFixed(2))))
    } else {
      setMode('default')
      setUsdInput(
        props.effectiveThreshold > 0
          ? String(Number(usdFromQuota(props.effectiveThreshold).toFixed(2)))
          : ''
      )
    }
    setOpen(true)
  }

  const mutation = useMutation({
    mutationFn: () => {
      let next = 0
      if (mode === 'off') {
        next = -1
      } else if (mode === 'custom') {
        const usd = Number(usdInput.trim())
        if (!Number.isFinite(usd) || usd <= 0) {
          throw new Error(t('Enter a positive USD amount'))
        }
        next = Math.max(1, Math.round(quotaFromUSD(usd)))
      }
      return props.scope === 'reseller'
        ? updateMyResellerLowBalanceThreshold(next)
        : updateMyOrgLowBalanceThreshold(next)
    },
    onSuccess: () => {
      toast.success(t('Low-balance alert updated'))
      queryClient.invalidateQueries({
        queryKey: [props.scope === 'reseller' ? 'reseller-self' : 'org-self'],
      })
      setOpen(false)
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  const label =
    props.threshold < 0
      ? t('Low-balance alert: Off')
      : props.effectiveThreshold > 0
        ? t('Low-balance alert: {{amount}}', {
            amount: formatQuotaWithCurrency(props.effectiveThreshold),
          })
        : t('Low-balance alert: Off')

  return (
    <>
      <button
        type='button'
        onClick={openDialog}
        className='text-muted-foreground hover:text-foreground mt-0.5 inline-flex items-center gap-1 text-[11px] transition-colors'
      >
        <Bell className='h-3 w-3' />
        <span>{label}</span>
      </button>
      <Dialog
        open={open}
        onOpenChange={setOpen}
        title={t('Low-balance alert')}
        description={t(
          'Notify organization administrators when the wallet balance drops below this threshold.'
        )}
        contentClassName='sm:max-w-md'
        footer={
          <>
            <Button
              variant='outline'
              onClick={() => setOpen(false)}
              disabled={mutation.isPending}
            >
              {t('Cancel')}
            </Button>
            <Button
              onClick={() => mutation.mutate()}
              disabled={
                mutation.isPending ||
                (mode === 'custom' &&
                  (!Number.isFinite(Number(usdInput.trim())) ||
                    Number(usdInput.trim()) <= 0))
              }
            >
              {mutation.isPending && (
                <Loader2 className='h-4 w-4 animate-spin' />
              )}
              {t('Save')}
            </Button>
          </>
        }
      >
        <div className='flex flex-col gap-3'>
          <label className='flex items-center gap-2 text-sm'>
            <input
              type='radio'
              name='low-balance-mode'
              checked={mode === 'default'}
              onChange={() => setMode('default')}
            />
            <span>{t('Use platform default threshold')}</span>
          </label>
          <label className='flex items-center gap-2 text-sm'>
            <input
              type='radio'
              name='low-balance-mode'
              checked={mode === 'custom'}
              onChange={() => setMode('custom')}
            />
            <span>{t('Custom threshold (USD)')}</span>
          </label>
          {mode === 'custom' && (
            <div className='flex flex-col gap-1.5 pl-6'>
              <Label htmlFor='low-balance-usd' className='text-xs'>
                {t('Alert when balance falls below (USD)')}
              </Label>
              <Input
                id='low-balance-usd'
                type='number'
                min='0.01'
                step='0.01'
                value={usdInput}
                onChange={(e) => setUsdInput(e.target.value)}
                placeholder='10'
                className='max-w-44 font-mono text-sm'
              />
            </div>
          )}
          <label className='flex items-center gap-2 text-sm'>
            <input
              type='radio'
              name='low-balance-mode'
              checked={mode === 'off'}
              onChange={() => setMode('off')}
            />
            <span>{t('Disable low-balance alerts')}</span>
          </label>
        </div>
      </Dialog>
    </>
  )
}
