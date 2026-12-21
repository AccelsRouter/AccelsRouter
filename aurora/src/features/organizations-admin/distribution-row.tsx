import { Fragment, type ReactNode, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { toIntlLocale } from '@/i18n/languages'
import { ChevronRight, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import {
  Breadcrumb,
  BreadcrumbList,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/components/ui/breadcrumb'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from '@/components/ui/collapsible'
import { ErrorState } from '@/components/error-state'
import { listOrganizations } from './api'
import type { Organization } from './types'

type Branch = 'customer' | 'secondary'

function BranchList(props: { owner: number; category: Branch }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [page, setPage] = useState(1)
  const pageSize = 10
  const { data, isError, refetch } = useQuery({
    queryKey: [
      'admin-organizations',
      'branch',
      props.owner,
      props.category,
      page,
      pageSize,
    ],
    queryFn: () =>
      listOrganizations({
        parent: String(props.owner),
        category: props.category,
        page,
        pageSize,
      }),
  })
  if (isError) return <ErrorState onRetry={() => void refetch()} />
  if (!data) return <Loader2 className='size-4 animate-spin' />
  const items = data.items ?? []
  const pages = Math.max(1, Math.ceil(data.total / pageSize))
  return (
    <div className='border-border ms-2 border-s ps-3'>
      <ul className='divide-border/50 divide-y'>
        {items.map((item) => {
          const link = (
            <Link
              className='text-primary break-all hover:underline'
              to='/organizations'
              search={{
                section:
                  props.category === 'customer' ? 'customer' : 'distributors',
                orgId: item.id,
              }}
            >
              {item.name}{' '}
              <span className='text-muted-foreground text-xs'>#{item.id}</span>
            </Link>
          )
          const count = item.distribution?.customers ?? 0
          return (
            <li key={item.id} className='py-1.5'>
              {props.category === 'customer' ? (
                link
              ) : (
                <Collapsible>
                  <div className='flex flex-wrap items-center gap-2'>
                    {link}
                    <CollapsibleTrigger
                      disabled={!count}
                      render={
                        <Button
                          size='sm'
                          variant='ghost'
                          className='group h-7'
                        />
                      }
                    >
                      <ChevronRight className='size-3 group-data-[panel-open]:rotate-90' />
                      {t('Direct customers')} {formatNumber(count, locale)}
                    </CollapsibleTrigger>
                  </div>
                  <CollapsibleContent>
                    <BranchList category='customer' owner={item.id} />
                  </CollapsibleContent>
                </Collapsible>
              )}
            </li>
          )
        })}
      </ul>
      {!items.length && (
        <p className='text-muted-foreground'>{t('No organizations yet.')}</p>
      )}
      {(pages > 1 || page > 1) && (
        <div className='flex items-center gap-2 pt-2'>
          <Button
            size='sm'
            variant='outline'
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            {t('Previous')}
          </Button>
          {formatNumber(page, locale)} / {formatNumber(pages, locale)}
          <Button
            size='sm'
            variant='outline'
            disabled={page >= pages}
            onClick={() => setPage(page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </div>
  )
}

export function DistributionRow(props: {
  org: Organization
  children: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [customers, setCustomers] = useState(false)
  const [secondary, setSecondary] = useState(false)
  const scope = props.org.distribution
  const name = (
    <span className='font-medium'>
      {props.org.name}{' '}
      <span className='text-muted-foreground text-xs'>#{props.org.id}</span>
    </span>
  )
  const showCustomers = customers && !!scope?.customers
  const showSecondary = secondary && !!scope?.children
  return (
    <>
      <tr className='hover:bg-muted/30'>
        <td className='px-3 py-2 align-middle'>
          {scope?.ancestors?.length ? (
            <Breadcrumb
              aria-label={t('Distribution path')}
              className='min-w-52'
            >
              <BreadcrumbList>
                {scope.ancestors.map((ancestor, index) => (
                  <Fragment key={ancestor.id}>
                    <BreadcrumbItem>
                      <BreadcrumbLink
                        render={
                          <Link
                            to='/organizations'
                            search={{
                              section: 'distributors',
                              orgId: ancestor.id,
                            }}
                          />
                        }
                      >
                        {index === 0
                          ? t('Tier 1 distributor')
                          : t('Tier 2 distributor')}{' '}
                        · {ancestor.name} #{ancestor.id}
                      </BreadcrumbLink>
                    </BreadcrumbItem>
                    <BreadcrumbSeparator />
                  </Fragment>
                ))}
                <BreadcrumbItem>
                  <BreadcrumbPage>{name}</BreadcrumbPage>
                </BreadcrumbItem>
              </BreadcrumbList>
            </Breadcrumb>
          ) : (
            name
          )}
          {scope && props.org.type === 'reseller' && (
            <div className='mt-1 flex flex-wrap gap-1'>
              <Button
                size='sm'
                variant={showCustomers ? 'secondary' : 'ghost'}
                disabled={!scope.customers}
                aria-expanded={showCustomers}
                onClick={() => setCustomers(!customers)}
              >
                <ChevronRight className={showCustomers ? 'rotate-90' : ''} />
                {t('Direct customers')} {formatNumber(scope.customers, locale)}
              </Button>
              {!props.org.parent_reseller_id && (
                <Button
                  size='sm'
                  variant={showSecondary ? 'secondary' : 'ghost'}
                  disabled={!scope.children}
                  aria-expanded={showSecondary}
                  onClick={() => setSecondary(!secondary)}
                >
                  <ChevronRight className={showSecondary ? 'rotate-90' : ''} />
                  {t('Tier 2 distributors')}{' '}
                  {formatNumber(scope.children, locale)}
                </Button>
              )}
            </div>
          )}
        </td>
        {props.children}
      </tr>
      {(showCustomers || showSecondary) && (
        <tr className='bg-muted/25'>
          <td colSpan={8} className='p-3'>
            <div className='sticky start-3 grid w-fit max-w-[80vw] gap-4 text-sm md:auto-cols-fr md:grid-flow-col'>
              {showCustomers && (
                <section>
                  <h4 className='mb-1 font-medium'>
                    {props.org.name} · {t('Direct customers')}
                  </h4>
                  <BranchList category='customer' owner={props.org.id} />
                </section>
              )}
              {showSecondary && (
                <section>
                  <h4 className='mb-1 font-medium'>
                    {props.org.name} · {t('Tier 2 distributors')}
                  </h4>
                  <BranchList category='secondary' owner={props.org.id} />
                </section>
              )}
            </div>
          </td>
        </tr>
      )}
    </>
  )
}
