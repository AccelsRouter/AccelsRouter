import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { exportDistributorStatement } from '@/features/organization-console/api'

export function StatementExport(props: {
  range?: { from: string; to: string }
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const download = useMutation({
    mutationFn: () => exportDistributorStatement(props.range),
    onError: (error) => handleServerError(error),
  })
  return (
    <Button
      size='sm'
      variant='outline'
      disabled={props.disabled || download.isPending}
      onClick={() => download.mutate()}
    >
      {t('Export CSV')}
    </Button>
  )
}
