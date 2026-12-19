import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import { formatNumber, formatTimestamp } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  distributorOffers,
  resolveDistributorOffer,
  type DistributorOffer,
} from '@/features/organization-console/api'

export function DistributorInvitations() {
  const { t, i18n } = useTranslation()
  const client = useQueryClient()
  const user = useAuthStore((s) => s.auth.user?.id)
  const [selected, setSelected] = useState<DistributorOffer>()
  const offers = useQuery({
    queryKey: ['distributor-offers', user],
    queryFn: distributorOffers,
    enabled: !!user,
  })
  const decision = useMutation({
    mutationFn: ({ id, accept }: { id: number; accept: boolean }) =>
      resolveDistributorOffer(id, accept),
    onSuccess: (_, v) => {
      if (v.accept) {
        useAuthStore.getState().auth.reset()
        window.location.assign('/sign-in')
      } else {
        void client.invalidateQueries({
          queryKey: ['distributor-offers', user],
        })
      }
    },
    onError: (e) => handleServerError(e),
  })
  return (
    <>
      {offers.data?.map((o) => (
        <section
          key={o.id}
          className='bg-primary/5 border-primary/20 flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4'
        >
          <div>
            <p className='font-semibold'>
              {o.parent_name} · {t('Tier 2 distributor')} · {o.name}
            </p>
            <p className='text-muted-foreground text-sm'>
              {t('Purchase rate')}{' '}
              {formatNumber(
                o.percent,
                toIntlLocale(i18n.resolvedLanguage || i18n.language)
              )}
              % · {t('Expires at')} {formatTimestamp(o.expires_at)}
            </p>
          </div>
          <div className='flex gap-2'>
            <Button
              variant='outline'
              disabled={decision.isPending}
              onClick={() => decision.mutate({ id: o.id, accept: false })}
            >
              {t('Decline')}
            </Button>
            <Button
              onClick={() => setSelected(o)}
              disabled={decision.isPending}
            >
              {t('Accept invitation')}
            </Button>
          </div>
        </section>
      ))}
      <ConfirmDialog
        open={!!selected}
        onOpenChange={(open) => {
          if (!open) setSelected(undefined)
        }}
        title={selected?.name}
        desc={t(
          'Accepting disables personal API keys and requires signing in again.'
        )}
        confirmText={t('Accept invitation')}
        isLoading={decision.isPending}
        handleConfirm={() =>
          selected && decision.mutate({ id: selected.id, accept: true })
        }
      />
    </>
  )
}
