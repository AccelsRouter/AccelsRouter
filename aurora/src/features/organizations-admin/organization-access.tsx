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
/*
Admin "Organizations" page — table of enterprise/reseller organizations
with create, edit, invoiced credit (top-up), and a per-org ledger dialog.

Backend: /api/admin/organizations (see controller/organization_admin.go).
*/
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  addSsoDomain,
  attachOrgAccount,
  deleteSsoDomain,
  listSsoDomains,
  listSsoProviders,
} from './api'
import { Field, Td, Th } from './organization-fields'
import { fmtTime } from './organization-format'
import type { Organization } from './types'

export function AttachAccountDialog(props: {
  org: Organization | null
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const org = props.org
  const [userId, setUserId] = useState('')
  const [budget, setBudget] = useState('')
  const [registeredBy, setRegisteredBy] = useState('')
  const [loadedId, setLoadedId] = useState<number | null>(null)

  if (org && org.id !== loadedId) {
    setLoadedId(org.id)
    setUserId('')
    setBudget('')
    setRegisteredBy('')
  }

  const mutation = useMutation({
    mutationFn: () =>
      attachOrgAccount({
        org_id: org!.id,
        user_id: Number(userId) || 0,
        monthly_budget: budget.trim() === '' ? 0 : Number(budget) || 0,
        registered_by: registeredBy.trim(),
      }),
    onSuccess: () => {
      toast.success(t('Account attached'))
      props.onSaved()
      props.onClose()
    },
    onError: (e) => handleServerError(e),
  })

  const canSubmit = Number(userId) > 0

  return (
    <Dialog open={!!org} onOpenChange={(o) => !o && props.onClose()}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Attach Account')}</DialogTitle>
          <DialogDescription>
            {t(
              'Bind an existing user to this organization by user ID. Their requests will be billed to the organization wallet. Fails if the user already belongs to an organization.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='flex flex-col gap-3'>
          <Field label={t('User ID')}>
            <Input
              type='number'
              value={userId}
              onChange={(e) => setUserId(e.target.value)}
            />
          </Field>
          <Field label={t('Monthly Budget (raw units, 0 = unlimited)')}>
            <Input
              type='number'
              value={budget}
              onChange={(e) => setBudget(e.target.value)}
            />
          </Field>
          <Field label={t('Deal Registration')}>
            <Input
              value={registeredBy}
              onChange={(e) => setRegisteredBy(e.target.value)}
            />
          </Field>
        </div>
        <DialogFooter className='gap-2'>
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={mutation.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            onClick={() => mutation.mutate()}
            disabled={!canSubmit || mutation.isPending}
            className='gap-1.5'
          >
            {mutation.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {t('Attach Account')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function SsoDomainsDialog(props: {
  org: Organization | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const org = props.org
  const [domain, setDomain] = useState('')
  const [provider, setProvider] = useState('oidc')

  const { data, isLoading } = useQuery({
    queryKey: ['admin-org-sso-domains', org?.id],
    queryFn: () => listSsoDomains(org!.id),
    enabled: !!org,
  })

  const { data: providers } = useQuery({
    queryKey: ['admin-sso-providers'],
    queryFn: listSsoProviders,
    enabled: !!org,
    staleTime: 60_000,
  })

  // Keep the selection valid: once the enabled-provider list loads, snap to the
  // first available one if the current pick is not among them.
  if (providers?.length && !providers.some((p) => p.slug === provider)) {
    setProvider(providers[0].slug)
  }

  const invalidate = () =>
    queryClient.invalidateQueries({
      queryKey: ['admin-org-sso-domains', org?.id],
    })

  const addMutation = useMutation({
    mutationFn: () => addSsoDomain(org!.id, domain.trim(), provider.trim()),
    onSuccess: () => {
      toast.success(t('SSO domain added'))
      setDomain('')
      setProvider('oidc')
      invalidate()
    },
    onError: (e) => handleServerError(e),
  })

  const deleteMutation = useMutation({
    mutationFn: (domainId: number) => deleteSsoDomain(org!.id, domainId),
    onSuccess: () => {
      toast.success(t('SSO domain removed'))
      invalidate()
    },
    onError: (e) => handleServerError(e),
  })

  const domains = data ?? []
  const noProviders = !!providers && providers.length === 0
  const canAdd =
    domain.trim().length > 0 &&
    provider.trim().length > 0 &&
    !noProviders &&
    !addMutation.isPending

  return (
    <Dialog
      open={!!org}
      onOpenChange={(o) => {
        if (!o) {
          setDomain('')
          setProvider('oidc')
          props.onClose()
        }
      }}
    >
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>
            {t('SSO Domains')}
            {org ? ` — ${org.name}` : ''}
          </DialogTitle>
          <DialogDescription>
            {t(
              'New users signing in with an email at one of these domains through the matching provider are automatically added to this organization.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='flex items-end gap-2'>
          <div className='flex-1'>
            <Field label={t('Domain')}>
              <Input
                value={domain}
                placeholder='example.com'
                onChange={(e) => setDomain(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && canAdd) addMutation.mutate()
                }}
              />
            </Field>
          </div>
          <div className='w-40'>
            <Field label={t('SSO Provider')}>
              <NativeSelect
                className='w-full'
                value={provider}
                onChange={(e) => setProvider(e.target.value)}
                disabled={!providers || providers.length === 0}
              >
                {(providers ?? []).map((p) => (
                  <NativeSelectOption key={p.slug} value={p.slug}>
                    {p.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Field>
          </div>
          <Button
            onClick={() => addMutation.mutate()}
            disabled={!canAdd}
            className='gap-1.5'
          >
            {addMutation.isPending && (
              <Loader2 className='h-4 w-4 animate-spin' />
            )}
            {t('Add')}
          </Button>
        </div>
        {noProviders && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'No OAuth providers are enabled. Enable an SSO/OAuth login method first.'
            )}
          </p>
        )}
        {isLoading ? (
          <div className='flex h-24 items-center justify-center'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : domains.length === 0 ? (
          <p className='text-muted-foreground py-6 text-center text-sm'>
            {t('No SSO domains configured.')}
          </p>
        ) : (
          <div className='border-border/60 max-h-[40vh] overflow-auto rounded-md border'>
            <table className='w-full text-sm'>
              <thead className='bg-muted/40 text-muted-foreground text-xs'>
                <tr>
                  <Th>{t('Domain')}</Th>
                  <Th>{t('Provider')}</Th>
                  <Th>{t('Created')}</Th>
                  <Th className='text-right'>{t('Action')}</Th>
                </tr>
              </thead>
              <tbody className='divide-border/60 divide-y'>
                {domains.map((d) => (
                  <tr key={d.id} className='hover:bg-muted/30'>
                    <Td className='font-mono text-[13px]'>{d.domain}</Td>
                    <Td className='font-mono text-[13px]'>{d.provider}</Td>
                    <Td className='text-muted-foreground text-xs whitespace-nowrap'>
                      {fmtTime(d.created_time)}
                    </Td>
                    <Td className='text-right'>
                      <Button
                        size='sm'
                        variant='ghost'
                        className='text-destructive hover:text-destructive h-7 gap-1.5'
                        onClick={() => deleteMutation.mutate(d.id)}
                        disabled={deleteMutation.isPending}
                      >
                        <Trash2 className='h-3.5 w-3.5' />
                        {t('Delete')}
                      </Button>
                    </Td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
