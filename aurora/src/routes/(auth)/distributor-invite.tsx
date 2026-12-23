/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { z } from 'zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { clearAuthenticatedClientState } from '@/lib/auth-session'
import { formatTimestamp, formatPercent } from '@/lib/format'
import { Button } from '@/components/ui/button'
import { logout } from '@/features/auth/api'
import { AuthLayout } from '@/features/auth/auth-layout'
import {
  acceptEmailDistributorInvitation,
  previewEmailDistributorInvitation,
} from '@/features/organization-console/api'

export const Route = createFileRoute('/(auth)/distributor-invite')({
  validateSearch: z.object({ code: z.string().optional() }),
  component: DistributorInvite,
})

function DistributorInvite() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const code = Route.useSearch().code ?? ''
  const user = useAuthStore((state) => state.auth.user)
  const preview = useQuery({
    queryKey: ['distributor-invitation-preview', code],
    queryFn: () => previewEmailDistributorInvitation(code),
    enabled: code.length > 0,
    retry: false,
  })
  const accept = useMutation({
    mutationFn: () => acceptEmailDistributorInvitation(code),
    onSuccess: () => {
      useAuthStore.getState().auth.reset()
      window.location.assign('/sign-in?redirect=%2Forganization')
    },
  })
  const match =
    !user ||
    user.email?.trim().toLowerCase() === preview.data?.email.toLowerCase()
  const destination = '/distributor-invite?code=' + encodeURIComponent(code)
  const switchAccount = useMutation({
    mutationFn: logout,
    onSuccess: (result) => {
      if (!result.success) {
        toast.error(t('Failed to sign out session'))
        return
      }
      clearAuthenticatedClientState(queryClient)
      window.location.assign(
        '/sign-in?redirect=' + encodeURIComponent(destination)
      )
    },
    onError: () => toast.error(t('Failed to sign out session')),
  })
  return (
    <AuthLayout>
      <div className='w-full space-y-5'>
        <h1 className='text-2xl font-semibold'>
          {t('Secondary distributor invitation')}
        </h1>
        {code && preview.isPending ? (
          <p className='text-muted-foreground'>{t('Loading invitation...')}</p>
        ) : preview.isError || !preview.data ? (
          <p role='alert' className='text-destructive'>
            {t('This invitation is invalid or has expired.')}
          </p>
        ) : (
          <div className='space-y-4 rounded-lg border p-5'>
            <p>
              {t(
                'You are invited to become a secondary distributor of {{parent}}.',
                { parent: preview.data.parent_name }
              )}
            </p>
            <dl className='space-y-2 text-sm'>
              <div>
                <dt className='text-muted-foreground'>
                  {t('Organization name')}
                </dt>
                <dd>{preview.data.name}</dd>
              </div>
              <div>
                <dt className='text-muted-foreground'>{t('Invited email')}</dt>
                <dd>{preview.data.email}</dd>
              </div>
              {preview.data.percent > 0 ? (
                <div>
                  <dt className='text-muted-foreground'>
                    {t('Purchase rate')}
                  </dt>
                  <dd>{formatPercent(preview.data.percent)}</dd>
                </div>
              ) : (
                <div>
                  <dt className='text-muted-foreground'>{t('Pricing')}</dt>
                  <dd>
                    {t('Per-model prices will be configured after you join.')}
                  </dd>
                </div>
              )}
              <div>
                <dt className='text-muted-foreground'>{t('Expires at')}</dt>
                <dd>{formatTimestamp(preview.data.expires_at)}</dd>
              </div>
            </dl>
            {user ? (
              <>
                {!match && (
                  <p role='alert' className='text-destructive text-sm'>
                    {t(
                      'Sign in with the invited email address to accept this invitation.'
                    )}
                  </p>
                )}
                {accept.isError && (
                  <p role='alert' className='text-destructive text-sm'>
                    {t('This invitation is invalid or has expired.')}
                  </p>
                )}
                {match ? (
                  <Button
                    disabled={accept.isPending}
                    onClick={() => accept.mutate()}
                  >
                    {t('Accept invitation')}
                  </Button>
                ) : (
                  <Button
                    variant='outline'
                    disabled={switchAccount.isPending}
                    onClick={() => switchAccount.mutate()}
                  >
                    {t('Use another account')}
                  </Button>
                )}
              </>
            ) : (
              <div className='flex flex-wrap gap-2'>
                <Button
                  render={
                    <Link to='/sign-up' search={{ redirect: destination }} />
                  }
                >
                  {t('Register and join')}
                </Button>
                <Button
                  variant='outline'
                  render={
                    <Link to='/sign-in' search={{ redirect: destination }} />
                  }
                >
                  {t('Already have an account? Sign in')}
                </Button>
              </div>
            )}
          </div>
        )}
      </div>
    </AuthLayout>
  )
}
