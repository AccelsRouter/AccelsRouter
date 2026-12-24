import { useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Download, Loader2, Upload } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { formatPercent } from '@/lib/format'
import { getServerMessage } from '@/lib/server-error-message'
import { parseRatePercent, percentInput } from '@/lib/wholesale-ratio'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  isDraftValid,
  type OrgModelLimitDraft,
} from '@/components/custom-org-model-limit-fields'
import { Dialog } from '@/components/dialog'

export type ModelPricingSheetRow = {
  row?: number
  model_name: string
  percent?: string
  daily_spend_usd?: string
  monthly_spend_usd?: string
  max_concurrency?: string
  rpm?: string
  tpm?: string
}

type ParseResponse = {
  rows: (Omit<ModelPricingSheetRow, 'percent'> & { ratio?: string })[]
  errors: { row: number; message: string }[]
}

export type SheetImportMode = 'merge' | 'replace'

export type ValidatedSheetRow = {
  row: number
  modelName: string
  percent: string
  limit: OrgModelLimitDraft
  hasLimit: boolean
  isMarkup: boolean
  error: string
}

export function ModelPricingSheetActions(props: {
  scope: 'admin' | 'reseller'
  catalog: string[]
  currentRows: ModelPricingSheetRow[]
  floorForModel?: (modelName: string) => number
  onApply: (rows: ValidatedSheetRow[], mode: SheetImportMode) => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [mode, setMode] = useState<SheetImportMode>('merge')
  const [parsed, setParsed] = useState<ParseResponse | null>(null)
  const [exporting, setExporting] = useState(false)

  const basePath =
    props.scope === 'admin'
      ? '/api/admin/organizations/model-pricing-sheet'
      : '/api/reseller/model-pricing-sheet'

  const catalogByLower = useMemo(() => {
    const map = new Map<string, string>()
    for (const m of props.catalog) {
      map.set(m.toLowerCase(), m)
    }
    return map
  }, [props.catalog])

  const parseMutation = useMutation({
    mutationFn: async (file: File) => {
      const form = new FormData()
      form.append('file', file)
      const res = await api.post<{
        success: boolean
        message?: string
        data?: ParseResponse
      }>(`${basePath}/parse`, form, {
        headers: { 'Content-Type': 'multipart/form-data' },
      })
      if (!res.data?.success || !res.data.data) {
        throw new Error(getServerMessage(res.data) || 'Failed to parse file')
      }
      return res.data.data
    },
    onSuccess: (data) => {
      setParsed(data)
    },
    onError: (e) => {
      toast.error(e instanceof Error ? t(e.message) : String(e))
    },
  })

  const handleExport = async () => {
    setExporting(true)
    try {
      const res = await api.post<Blob>(
        `${basePath}/export`,
        {
          rows: props.currentRows.map(({ percent, ...row }) => ({
            ...row,
            ratio: percent?.trim() ? String(parseRatePercent(percent)) : '',
          })),
        },
        { responseType: 'blob' }
      )
      const blob = new Blob([res.data], {
        type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      })
      const url = window.URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = 'model-pricing.xlsx'
      document.body.appendChild(a)
      a.click()
      a.remove()
      window.URL.revokeObjectURL(url)
    } catch (e) {
      toast.error(e instanceof Error ? t(e.message) : String(e))
    } finally {
      setExporting(false)
    }
  }

  const { floorForModel } = props
  const validatedRows = useMemo<ValidatedSheetRow[]>(() => {
    if (!parsed) return []
    const seen = new Set<string>()
    return parsed.rows.map((r) => {
      const canonical = catalogByLower.get(r.model_name.trim().toLowerCase())
      const ratioRaw = (r.ratio ?? '').trim()
      const limit: OrgModelLimitDraft = {
        dailyUsd: (r.daily_spend_usd ?? '').trim(),
        monthlyUsd: (r.monthly_spend_usd ?? '').trim(),
        concurrency: (r.max_concurrency ?? '').trim(),
        rpm: (r.rpm ?? '').trim(),
        tpm: (r.tpm ?? '').trim(),
      }
      const hasLimit = Object.values(limit).some((v) => v !== '')
      const ratioNum = ratioRaw ? Number(ratioRaw) : 1
      const percent = ratioRaw ? percentInput(ratioNum) : ''
      let error = ''
      if (!canonical) {
        error = t('Model not in available catalog')
      } else if (seen.has(canonical)) {
        error = t('Duplicate model in sheet')
      } else if (ratioRaw) {
        if (!Number.isFinite(parseRatePercent(percent))) {
          error = t('Enter a whole percentage from 1 to 200')
        } else if (floorForModel) {
          const floor = floorForModel(canonical)
          if (ratioNum < floor) {
            error = t('Below wholesale floor ({{floor}})', {
              floor: formatPercent(floor * 100),
            })
          }
        }
      }
      if (!error && hasLimit && !isDraftValid(limit)) {
        error = t('Invalid limit values')
      }
      if (canonical) seen.add(canonical)
      return {
        row: r.row ?? 0,
        modelName: canonical ?? r.model_name,
        percent,
        limit,
        hasLimit,
        isMarkup: ratioRaw !== '' && Number.isFinite(ratioNum) && ratioNum > 1,
        error,
      }
    })
  }, [parsed, catalogByLower, floorForModel, t])

  const validRows = useMemo(
    () => validatedRows.filter((r) => !r.error),
    [validatedRows]
  )
  const invalidCount =
    validatedRows.filter((r) => Boolean(r.error)).length +
    (parsed?.errors.length ?? 0)

  const handleApply = () => {
    if (validRows.length === 0) return
    props.onApply(validRows, mode)
    toast.success(
      t('Applied {{count}} model(s) from spreadsheet', {
        count: validRows.length,
      })
    )
    setOpen(false)
    setParsed(null)
  }

  return (
    <>
      <Button
        type='button'
        size='xs'
        variant='outline'
        className='gap-1'
        disabled={
          exporting ||
          props.currentRows.some(
            (r) =>
              !!r.percent?.trim() &&
              !Number.isFinite(parseRatePercent(r.percent))
          )
        }
        onClick={handleExport}
      >
        {exporting ? (
          <Loader2 className='h-3 w-3 animate-spin' />
        ) : (
          <Download className='h-3 w-3' />
        )}
        {t('Export .xlsx')}
      </Button>
      <Button
        type='button'
        size='xs'
        variant='outline'
        className='gap-1'
        onClick={() => {
          setParsed(null)
          setOpen(true)
        }}
      >
        <Upload className='h-3 w-3' />
        {t('Import sheet')}
      </Button>

      <Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) setParsed(null)
        }}
        title={t('Import models & discounts from spreadsheet')}
        description={t(
          'Use model_name and optional rate_percent (85 or 85%) in XLSX or CSV. Older ratio columns still use multipliers.'
        )}
        contentClassName='sm:max-w-3xl'
        bodyClassName='space-y-3'
        footer={
          <>
            <Button variant='outline' onClick={() => setOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button
              disabled={validRows.length === 0 || parseMutation.isPending}
              onClick={handleApply}
            >
              {t('Apply {{count}} valid row(s)', { count: validRows.length })}
            </Button>
          </>
        }
      >
        <div className='flex flex-wrap items-center gap-3'>
          <Input
            type='file'
            accept='.xlsx,.csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,text/csv'
            className='max-w-sm text-xs'
            onChange={(e) => {
              const f = e.target.files?.[0]
              if (f) parseMutation.mutate(f)
            }}
          />
          <div className='flex items-center gap-3 text-xs'>
            <label className='flex items-center gap-1.5'>
              <input
                type='radio'
                name='sheet-import-mode'
                checked={mode === 'merge'}
                onChange={() => setMode('merge')}
              />
              {t('Merge into current')}
            </label>
            <label className='flex items-center gap-1.5'>
              <input
                type='radio'
                name='sheet-import-mode'
                checked={mode === 'replace'}
                onChange={() => setMode('replace')}
              />
              {t('Replace all')}
            </label>
          </div>
          {parseMutation.isPending && (
            <Loader2 className='text-muted-foreground h-4 w-4 animate-spin' />
          )}
        </div>

        {parsed && (
          <div className='space-y-2'>
            <div className='flex flex-wrap items-center gap-2 text-xs'>
              <Badge variant='secondary'>
                {t('Valid')}: {validRows.length}
              </Badge>
              {invalidCount > 0 && (
                <Badge variant='destructive'>
                  {t('Skipped / Errors')}: {invalidCount}
                </Badge>
              )}
            </div>
            {parsed.errors.length > 0 && (
              <div className='bg-destructive/10 text-destructive rounded-md p-2 text-xs'>
                {parsed.errors.map((err, idx) => (
                  <div key={idx}>
                    {t('Row {{row}}: {{message}}', {
                      row: err.row,
                      message: t(err.message),
                    })}
                  </div>
                ))}
              </div>
            )}
            <div className='max-h-72 overflow-auto rounded-md border'>
              <table className='w-full text-xs'>
                <thead className='bg-muted/40 sticky top-0 text-left'>
                  <tr>
                    <th className='px-2 py-1.5 font-medium'>#</th>
                    <th className='px-2 py-1.5 font-medium'>{t('Model')}</th>
                    <th className='px-2 py-1.5 font-medium'>
                      {t('Discount (% of list price)')}
                    </th>
                    <th className='px-2 py-1.5 font-medium'>{t('Status')}</th>
                  </tr>
                </thead>
                <tbody className='divide-border/50 divide-y'>
                  {validatedRows.map((r, i) => (
                    <tr
                      key={`${r.row}-${i}`}
                      className={r.error ? 'bg-destructive/5' : ''}
                    >
                      <td className='text-muted-foreground px-2 py-1 tabular-nums'>
                        {r.row}
                      </td>
                      <td className='px-2 py-1 font-mono'>{r.modelName}</td>
                      <td className='px-2 py-1 tabular-nums'>
                        {r.percent ? (
                          <span
                            className={
                              r.isMarkup
                                ? 'font-semibold text-amber-600 dark:text-amber-400'
                                : ''
                            }
                          >
                            {formatPercent(Number(r.percent))}
                          </span>
                        ) : (
                          <span className='text-muted-foreground'>
                            {t('Default')}
                          </span>
                        )}
                      </td>
                      <td className='px-2 py-1'>
                        {r.error ? (
                          <span className='text-destructive'>{r.error}</span>
                        ) : (
                          <span className='text-emerald-600 dark:text-emerald-400'>
                            {t('Ready')}
                          </span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </Dialog>
    </>
  )
}
