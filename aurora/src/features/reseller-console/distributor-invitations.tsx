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
  teamInvitations,
  distributorOffers,
  resolveDistributorOffer,
  type DistributorOffer,
} from '@/features/organization-console/api'
import { useTeamAction } from './team-actions'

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
        // Membership changes revoke this session. Drop the in-memory user cache.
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
      <TeamInvitations />
      {offers.data?.map((o) => (
        <section
          key={o.id}
          className='bg-primary/5 border-primary/20 flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4'
        >
          <div>
            <p className='font-semibold'>
              {o.parent_name} · {t('Distributor')} · {o.name}
            </p>
            <p className='text-muted-foreground text-sm'>
              {o.percent > 0 ? (
                <>
                  {t('Purchase rate')}{' '}
                  {formatNumber(
                    o.percent,
                    toIntlLocale(i18n.resolvedLanguage || i18n.language)
                  )}
                  % ·{' '}
                </>
              ) : (
                <>
                  {t('Per-model prices will be configured after you join.')}{' '}
                  ·{' '}
                </>
              )}
              {t('Expires at')} {formatTimestamp(o.expires_at)}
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

function TeamInvitations() {
  const { t } = useTranslation()
  const user = useAuthStore((s) => s.auth.user?.id)
  const { pending, choose, dialogs } = useTeamAction()
  const invites = useQuery({
    queryKey: ['team-invites', 'received', user],
    enabled: !!user,
    queryFn: () => teamInvitations(false),
  })
  return (
    <>
      {invites.data?.map((row) => {
        const request = { org_id: row.org_id, target: row.id }
        const name = row.org_name + ' #' + row.org_id
        const description = t(
          'You can manage customers, pricing and business funds. Accepting disables personal API keys and signs you out.'
        )
        return (
          <section
            key={row.id}
            className='bg-primary/5 space-y-2 rounded-xl border p-4'
          >
            <h3 className='font-semibold'>
              {t('Distributor administrator invitation')} · {name}
            </h3>
            <p className='text-muted-foreground text-sm'>{description}</p>
            <div className='flex flex-wrap items-center gap-2'>
              <span className='me-auto text-sm'>
                {t('Expires at')} {formatTimestamp(row.expires_at)}
              </span>
              <Button
                variant='outline'
                disabled={pending}
                onClick={() =>
                  choose({
                    request: { ...request, action: 'decline' },
                    title: t('Decline'),
                    description: name,
                  })
                }
              >
                {t('Decline')}
              </Button>
              <Button
                disabled={pending}
                onClick={() =>
                  choose({
                    request: { ...request, action: 'accept' },
                    title: t('Accept invitation') + ' · ' + name,
                    description,
                  })
                }
              >
                {t('Accept invitation')}
              </Button>
            </div>
          </section>
        )
      })}
      {dialogs}
    </>
  )
}
