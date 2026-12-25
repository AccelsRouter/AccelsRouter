import { useId, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatPercent } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { ratioForModel, sourceRateModel } from '@/lib/wholesale-ratio'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { DistributorRateInput } from '@/components/distributor-rate-input'
import {
  changeDistributor,
  type DistributorNetworkData,
  type SubReseller,
} from '@/features/organization-console/api'
import type { OrgSelf } from '@/features/organization-console/types'
import { rate } from './lib/distributor-forms'
import { ModelRates, PendingModels } from './model-rates'

function useTerms() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: changeDistributor,
    onSettled: () => {
      for (const key of [
        'sub-resellers',
        'reseller-self',
        'reseller-audit',
        'org-context',
        'reseller-customers',
      ])
        void client.invalidateQueries({ queryKey: [key] })
    },
    onError: (e) => handleServerError(e),
  })
}
export function DistributorActions(props: {
  child: SubReseller
  data: DistributorNetworkData
}) {
  const { t } = useTranslation()
  const id = useId()
  const child = props.child
  const current = Math.round((child.rates['*'] ?? 1) * 100)
  const [value, setValue] = useState('')
  const [action, setAction] = useState<'pause' | 'resume' | 'price'>('price')
  const [open, setOpen] = useState(false)
  const mutation = useTerms()
  const toggle = child.parent_paused ? t('Resume') : t('Pause')
  const [editing, setEditing] = useState(false)
  const pricing = action === 'price'
  const catalog = child.catalog ?? props.data.catalog
  const blocked =
    open && pricing
      ? catalog.filter(
          (name) =>
            ratioForModel(name, { ...child.rates, '*': Number(value) / 100 }) <
            ratioForModel(name, props.data.rates)
        )
      : []
  const invalid = pricing
    ? !rate.safeParse(value).success || blocked.length === catalog.length
    : !value.trim()
  const start = (mode: typeof action) => {
    setAction(mode)
    setValue(mode === 'price' ? String(current) : '')
    setOpen(true)
  }
  return (
    <>
      <Button
        variant={child.awaiting_prices ? 'default' : 'outline'}
        disabled={
          !!child.pending_percent ||
          child.parent_paused ||
          child.status !== 'active'
        }
        onClick={() => setEditing(true)}
      >
        {t('Model access and pricing')}
        {/* A paused or suspended child cannot accept anything, so the badge the
            list shows and this label must agree on which state owns the row. */}
        {child.pending_models &&
          !child.parent_paused &&
          child.status === 'active' &&
          ' · ' + t('Awaiting acceptance')}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button variant='outline' />}>
          {t('More')}
        </DropdownMenuTrigger>
        <DropdownMenuContent align='end'>
          {!child.pricing_by_model && (
            <DropdownMenuItem
              disabled={
                !!child.pending_models ||
                !!child.pending_percent ||
                child.parent_paused ||
                child.status !== 'active'
              }
              onClick={() => start('price')}
            >
              {t('Default purchase rate')}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem
            disabled={child.status !== 'active'}
            onClick={() => start(child.parent_paused ? 'resume' : 'pause')}
          >
            {toggle}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {editing && (
        <ModelRates
          key={child.config_version}
          child={child}
          data={props.data}
          close={() => setEditing(false)}
          saving={mutation.isPending}
          submit={(models) =>
            mutation.mutate(
              {
                child_id: child.id,
                action: 'models',
                ...(child.sources && {
                  confirmed_sources: Object.fromEntries(
                    Object.keys(models)
                      .map(sourceRateModel)
                      .filter((name) => Object.hasOwn(child.sources!, name))
                      .map((name) => [name, child.sources![name]])
                  ),
                }),
                config_version: child.config_version,
                models,
              },
              { onSuccess: () => setEditing(false) }
            )
          }
        />
      )}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={child.name}
        desc={
          pricing
            ? t(
                'Increases require acceptance. Reductions apply to new requests immediately.'
              )
            : t('Direct-pay customers keep access to their own balance.')
        }
        disabled={invalid}
        isLoading={mutation.isPending}
        confirmText={pricing ? t('Save') : toggle}
        handleConfirm={() =>
          mutation.mutate(
            {
              child_id: child.id,
              action,
              config_version: child.config_version,
              percent: pricing ? Number(value) : undefined,
              reason: pricing ? undefined : value,
            },
            { onSuccess: () => setOpen(false) }
          )
        }
      >
        <Label htmlFor={id}>
          {pricing ? t('Purchase rate (%)') : t('Reason')}
        </Label>
        {pricing ? (
          <DistributorRateInput
            id={id}
            value={value}
            onChange={(e) => setValue(e.target.value)}
          />
        ) : (
          <Input
            id={id}
            maxLength={200}
            type='text'
            value={value}
            onChange={(e) => setValue(e.target.value)}
          />
        )}
        {pricing && (
          <p>
            {formatPercent(current)} →{' '}
            {value.trim() !== '' && Number.isFinite(Number(value))
              ? formatPercent(Number(value))
              : '-'}
          </p>
        )}
        {blocked.length > 0 && (
          <p className='text-destructive max-h-32 overflow-auto text-xs'>
            {t('Below cost')} · {blocked.join(', ')}
          </p>
        )}
      </ConfirmDialog>
    </>
  )
}

export function WalletSource(props: { org: OrgSelf }) {
  const { t } = useTranslation()
  const mutation = useTerms()
  const [open, setOpen] = useState(false)
  const org = props.org
  const other = org.direct_wallet ? org.grant_quota : org.paid_credit
  const target = org.direct_wallet
    ? t('Credit from primary distributor')
    : t('Direct top-up balance')
  const title = target + ' · ' + formatQuotaWithCurrency(other ?? 0)
  return (
    <>
      {!!other && (
        <span className='text-muted-foreground text-xs'>
          {t('Inactive account')} · {title}
        </span>
      )}
      {org.wallet_quota === 0 &&
        org.status === 'active' &&
        !(org.direct_wallet && org.parent_paused) && (
          <Button size='sm' variant='outline' onClick={() => setOpen(true)}>
            {t('Switch balance')} · {target}
          </Button>
        )}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={title}
        desc={t(
          'New requests use only the selected balance. Existing tasks keep their original payment source.'
        )}
        isLoading={mutation.isPending}
        confirmText={t('Switch balance')}
        handleConfirm={() =>
          mutation.mutate(
            {
              action: org.direct_wallet ? 'wallet_grant' : 'wallet_direct',
              config_version: org.config_version,
            },
            { onSuccess: () => setOpen(false) }
          )
        }
      />
    </>
  )
}

export function PendingRate(props: { org: OrgSelf }) {
  const { t } = useTranslation()
  const mutation = useTerms()
  const org = props.org
  const [open, setOpen] = useState(false)
  if (org.pending_models && !org.parent_paused && org.status === 'active')
    return (
      <PendingModels
        key={org.config_version}
        byModel={org.model_scope === 'quoted'}
        pending={org.pending_models}
        rates={org.wholesale_ratios ?? {}}
        saving={mutation.isPending}
        decide={(action) =>
          mutation.mutate({ action, config_version: org.config_version })
        }
      />
    )
  if (!org.pending_percent || org.parent_paused || org.status !== 'active')
    return null
  const decide = (action: 'accept' | 'decline') =>
    mutation.mutate(
      {
        action,
        percent: org.pending_percent,
        config_version: org.config_version,
      },
      { onSuccess: () => setOpen(false) }
    )
  const summary =
    Math.round((org.wholesale_ratios?.['*'] ?? 1) * 100) +
    '% → ' +
    org.pending_percent +
    '%'
  return (
    <div className='bg-muted/40 flex flex-wrap items-center gap-3 rounded-lg border p-3'>
      <strong>
        {t('Purchase rate')} · {summary}
      </strong>
      <Button disabled={mutation.isPending} onClick={() => setOpen(true)}>
        {t('Accept')}
      </Button>
      <Button
        variant='outline'
        disabled={mutation.isPending}
        onClick={() => decide('decline')}
      >
        {t('Decline')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={summary}
        desc={t(
          'Accepting changes your cost for new requests. Review customer prices first.'
        )}
        handleConfirm={() => decide('accept')}
        isLoading={mutation.isPending}
        confirmText={t('Accept')}
      />
    </div>
  )
}
