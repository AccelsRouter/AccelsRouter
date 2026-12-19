import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { getDistributorTeam } from '@/features/organization-console/api'
import { Th, Td, fmtTime } from '@/features/organization-console/shared'

export function DistributorTeam({ id }: { id: number }) {
  const { t } = useTranslation()
  const team = useQuery({
    queryKey: ['reseller-team', id],
    queryFn: getDistributorTeam,
  })
  if (team.isLoading) return <LoadingState />
  if (team.isError) return <ErrorState onRetry={() => void team.refetch()} />
  return (
    <section className='space-y-3'>
      <p className='text-muted-foreground text-sm'>
        {t('The platform manages access for these distributor administrators.')}
      </p>
      <div className='overflow-x-auto rounded-lg border'>
        <table className='w-full text-sm'>
          <thead className='bg-muted/40'>
            <tr>
              <Th>{t('Username')}</Th>
              <Th>{t('User ID')}</Th>
              <Th>{t('Status')}</Th>
              <Th>{t('Created At')}</Th>
            </tr>
          </thead>
          <tbody className='divide-y'>
            {team.data?.map((m) => (
              <tr key={m.user_id}>
                <Td>{m.username}</Td>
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
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}
