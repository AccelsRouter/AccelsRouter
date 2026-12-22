import { useState, useEffect } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { handleServerError } from '@/lib/handle-server-error'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  SecureVerificationDialog,
  useSecureVerification,
  type DistributorTeamAction,
} from '@/features/auth/secure-verification'
import { manageTeam } from '@/features/organization-console/api'

type Decision = {
  request: DistributorTeamAction
  title: string
  description: string
}

export function useTeamAction() {
  const { t } = useTranslation()
  const [selected, setSelected] = useState<Decision>()
  const [pending, setPending] = useState(false)
  const client = useQueryClient()
  const verification = useSecureVerification()
  const cancel = verification.cancel
  useEffect(() => () => cancel(), [cancel])
  async function confirm() {
    if (!selected || pending) return
    const { request, title, description } = selected
    setSelected(undefined)
    setPending(true)
    try {
      const proof = await verification.requestVerification({
        scope: 'distributor.team',
        context: request,
        title,
        description,
      })
      if (!proof) return
      await manageTeam(request, proof.proof_token)
      if (request.action === 'accept') {
        useAuthStore.getState().auth.reset()
        // Membership changes revoke this session. Drop the in-memory user cache.
        window.location.assign('/sign-in')
        return
      }
      toast.success(t('Success'))
      await Promise.all(
        ['team-invites', 'reseller-team', 'reseller-audit'].map((key) =>
          client.invalidateQueries({ queryKey: [key] })
        )
      )
    } catch (e) {
      handleServerError(e)
    } finally {
      setPending(false)
    }
  }
  return {
    pending,
    choose: setSelected,
    dialogs: (
      <>
        <ConfirmDialog
          open={!!selected}
          onOpenChange={(open) => {
            if (!open) setSelected(undefined)
          }}
          title={selected?.title}
          desc={selected?.description ?? ''}
          confirmText={t('Confirm')}
          handleConfirm={() => void confirm()}
        />
        <SecureVerificationDialog {...verification.dialogProps} />
      </>
    ),
  }
}
