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
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { getUsageBodyStructure, type UsageBodySummary } from '../../api'
import { DetailSection } from './log-detail-layout'

function BodyStructure(props: {
  label: string
  summary: UsageBodySummary
}) {
  const { t } = useTranslation()
  let omitted = ''
  switch (props.summary.omitted) {
    case 'empty':
      omitted = t('The body is empty')
      break
    case 'binary':
      omitted = t('Binary or multipart body omitted')
      break
    case 'size_limit':
      omitted = t('Body exceeds the structure capture limit')
      break
    case 'non_json':
      omitted = t('Non-JSON body omitted')
      break
  }
  const structure = JSON.stringify(props.summary.structure ?? null, null, 2)
  return (
    <DetailSection label={props.label}>
      <div className='flex min-w-0 items-center justify-between gap-2'>
        <span className='text-muted-foreground min-w-0 text-xs break-all'>
          {props.summary.content_type || '-'}
        </span>
        {!omitted && <CopyButton value={structure} className='size-6' />}
      </div>
      {omitted ? (
        <p className='text-muted-foreground text-xs'>{omitted}</p>
      ) : (
        <pre
          tabIndex={0}
          aria-label={props.label}
          className='max-h-64 min-w-0 overflow-auto text-xs whitespace-pre-wrap break-all'
        >
          {structure}
        </pre>
      )}
    </DetailSection>
  )
}

// Read-only structural preview; full values never enter the browser or clipboard.
export function BodyStructuresSection(props: {
  requestId?: string
  open: boolean
  isAdmin: boolean
  logType: number
}) {
  const { t } = useTranslation()
  // Recording is opt-in per API key, so the section stays mounted for admins and
  // simply renders nothing when the request was not captured.
  const visible = props.isAdmin && (props.logType === 2 || props.logType === 5)
  const query = useQuery({
    queryKey: ['usage-body-structure', props.requestId],
    queryFn: ({ signal }) => getUsageBodyStructure(props.requestId!, signal),
    enabled: visible && props.open && !!props.requestId,
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
    retry: 1,
    meta: { errorToast: false },
  })
  if (!visible) return null
  // Nothing was recorded for this request: the key's switch is off, the record
  // already expired, or the request never reached the relay.
  if (!query.isFetching && !query.isError && !query.data) return null

  return (
    <div className='min-w-0 space-y-2'>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Body structures are shown for API keys with debug on. Prompts, message content and credentials are masked; arrays and stream events are sampled.'
        )}
      </p>
      {query.isFetching && (
        <LoadingState inline size='sm' message={t('Loading...')} />
      )}
      {query.isError && (
        <ErrorState
          title={t('Failed to load body structures')}
          onRetry={() => {
            void query.refetch()
          }}
          className='min-h-0 p-2'
        />
      )}
      {query.data && (
        <>
          <BodyStructure
            label={t('Request body structure')}
            summary={query.data.request}
          />
          <BodyStructure
            label={t('Response body structure')}
            summary={query.data.response}
          />
        </>
      )}
    </div>
  )
}
