import { useId, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { handleServerError } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  requestDistributorManagement,
  type DistributorNetworkData,
} from '@/features/organization-console/api'
import {
  managementRequest,
  type ManagementRequestFields,
} from './lib/distributor-forms'

export function ManagementRequest(props: {
  orgId: number
  request: DistributorNetworkData['management_request']
}) {
  const { t } = useTranslation()
  const reasonId = useId()
  const [open, setOpen] = useState(false)
  const client = useQueryClient()
  const form = useForm<ManagementRequestFields>({
    resolver: zodResolver(managementRequest),
    defaultValues: { reason: '' },
  })
  const refresh = () =>
    client.invalidateQueries({ queryKey: ['sub-resellers', props.orgId] })
  const submit = useMutation({
    mutationFn: (values: ManagementRequestFields) =>
      requestDistributorManagement(values.reason),
    onSuccess: async () => {
      setOpen(false)
      await refresh()
    },
    onError: (error) => {
      handleServerError(error)
      void refresh()
    },
  })
  if (props.request?.status === 'pending') {
    return (
      <div className='flex items-center gap-2' role='status'>
        <Badge variant='secondary'>{t('Pending platform review')}</Badge>
        <Button size='sm' variant='outline' onClick={() => void refresh()}>
          {t('Refresh')}
        </Button>
      </div>
    )
  }
  return (
    <div className='flex flex-col items-start gap-2'>
      {props.request?.status === 'rejected' && (
        <p role='status' className='text-muted-foreground text-sm'>
          {t('Application rejected')}
          {props.request.review_note && `: ${props.request.review_note}`}
        </p>
      )}
      <Button
        onClick={() => {
          form.reset()
          setOpen(true)
        }}
      >
        {t('Request secondary distributor management')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('Request secondary distributor management')}
        desc={t(
          'Platform approval enables invitations, credit recovery, suspension and purchase price changes for secondary distributors.'
        )}
        confirmText={t('Submit application')}
        isLoading={submit.isPending}
        handleConfirm={form.handleSubmit((values) => submit.mutate(values))}
      >
        <Label htmlFor={reasonId}>{t('Reason (optional)')}</Label>
        <Textarea
          id={reasonId}
          maxLength={255}
          rows={3}
          {...form.register('reason')}
        />
      </ConfirmDialog>
    </div>
  )
}
