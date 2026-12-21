import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import {
  getDistributorTeam,
  teamInvitations,
} from '@/features/organization-console/api'
import { Th, Td, fmtTime } from '@/features/organization-console/shared'
import { useTeamAction } from './team-actions'

export function DistributorTeam({ id, owner }: { id: number; owner: boolean }) {
  const { t } = useTranslation()
  const user = useAuthStore((s) => s.auth.user?.id)
  const [input, setInput] = useState('')
  const { pending, choose, dialogs } = useTeamAction()
  const target = Number(input)
  const sent = useQuery({
    queryKey: ['team-invites', 'sent', id, user],
    queryFn: () => teamInvitations(true),
    enabled: owner,
  })
  const team = useQuery({
    queryKey: ['reseller-team', id],
    queryFn: getDistributorTeam,
  })
  if (team.isLoading) return <LoadingState />
  if (team.isError) return <ErrorState onRetry={() => void team.refetch()} />
  return (
    <section className='space-y-3'>
      {owner && (
        <>
          <div className='flex flex-wrap gap-2'>
            <Input
              aria-label={t('User ID')}
              placeholder={t('User ID')}
              className='w-48'
              value={input}
              inputMode='numeric'
              onChange={(e) => setInput(e.target.value.replace(/\D/g, ''))}
            />
            <Button
              disabled={
                pending ||
                !Number.isSafeInteger(target) ||
                target < 1 ||
                target === user ||
                team.data?.some((m) => m.user_id === target)
              }
              onClick={() =>
                choose({
                  request: { action: 'invite', org_id: id, target },
                  title: t('Invite administrator') + ' · #' + target,
                  description: t(
                    'Administrators can manage customers, pricing and business funds. Only the owner can manage team access.'
                  ),
                })
              }
            >
              {t('Invite administrator')}
            </Button>
          </div>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Administrators can manage customers, pricing and business funds. Only the owner can manage team access.'
            )}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Eligible users can accept on their dashboard within 7 days. Sending again replaces the previous invitation.'
            )}
          </p>
          {sent.isError && <ErrorState onRetry={() => void sent.refetch()} />}
          {sent.data?.map((row) => (
            <div
              key={row.id}
              className='flex flex-wrap items-center gap-3 rounded-lg border p-3 text-sm'
            >
              <span>
                #{row.user_id} · {t('Pending')}
              </span>
              <span className='text-muted-foreground me-auto'>
                {t('Expires at')} {fmtTime(row.expires_at)}
              </span>
              <Button
                variant='outline'
                size='sm'
                disabled={pending}
                onClick={() =>
                  choose({
                    request: { action: 'cancel', target: row.id, org_id: id },
                    title: t('Revoke invitation'),
                    description: '#' + row.user_id,
                  })
                }
              >
                {t('Revoke invitation')}
              </Button>
            </div>
          ))}
        </>
      )}
      {dialogs}
      <div className='overflow-x-auto rounded-lg border'>
        <table className='w-full text-sm'>
          <thead className='bg-muted/40'>
            <tr>
              <Th>{t('Username')}</Th>
              <Th>{t('User ID')}</Th>
              <Th>{t('Status')}</Th>
              <Th>{t('Created At')}</Th>
              {owner && <Th>{t('Action')}</Th>}
            </tr>
          </thead>
          <tbody className='divide-y'>
            {team.data?.map((m) => (
              <tr key={m.user_id}>
                <Td>
                  {m.username}{' '}
                  {owner && m.user_id === user && (
                    <Badge variant='outline'>{t('Owner')}</Badge>
                  )}
                </Td>
                <Td>#{m.user_id}</Td>
                <Td>
                  <Badge
                    variant={
                      m.status === 'suspended' ? 'destructive' : 'outline'
                    }
                  >
                    {m.status === 'suspended' ? t('Suspended') : t('Active')}
                  </Badge>
                </Td>
                <Td>{m.created_time ? fmtTime(m.created_time) : '—'}</Td>
                {owner && (
                  <Td>
                    {m.user_id !== user && m.status !== 'suspended' && (
                      <Button
                        size='sm'
                        variant='outline'
                        disabled={pending}
                        onClick={() =>
                          choose({
                            request: {
                              action: 'remove',
                              org_id: id,
                              target: m.user_id,
                            },
                            title:
                              t('Remove administrator') +
                              ' · ' +
                              m.username +
                              ' #' +
                              m.user_id,
                            description: t(
                              'This removes team access, disables their distributor keys and signs them out.'
                            ),
                          })
                        }
                      >
                        {t('Remove administrator')}
                      </Button>
                    )}
                  </Td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}
