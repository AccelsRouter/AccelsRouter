import type { TFunction } from 'i18next'
import {
  Building2,
  ClipboardCheck,
  FileChartColumn,
  Handshake,
  ReceiptText,
  Scale,
  Users,
  UsersRound,
  Wallet,
} from 'lucide-react'
import { ROLE } from '@/lib/roles'
import type { NavGroup } from '../types'

export const customerSections = [
  'direct',
  'distributors',
  'customer',
  'approvals',
  'directory',
] as const
export const financeSections = [
  'topups',
  'settlements',
  'reports',
  'channels',
] as const
export type CustomerSection = (typeof customerSections)[number]
export type FinanceSection = (typeof financeSections)[number]

export function adminWorkspace(t: TFunction, role: number): NavGroup[] {
  if (role < ROLE.ADMIN) return []
  return [
    {
      id: 'customers',
      title: t('Customers & distribution'),
      items: [
        { title: t('User management'), url: '/users', icon: Users },
        {
          title: t('Enterprise customers'),
          url: '/organizations',
          customerSection: 'direct',
          icon: Building2,
        },
        {
          title: t('Distributor management'),
          icon: Handshake,
          items: [
            {
              title: t('All distributors'),
              url: '/organizations',
              customerSection: 'distributors',
              icon: Handshake,
            },
            {
              title: t('Distributor customers'),
              url: '/organizations',
              customerSection: 'customer',
              icon: UsersRound,
            },
          ],
        },
        {
          title: t('Applications & approvals'),
          url: '/organizations',
          customerSection: 'approvals',
          icon: ClipboardCheck,
        },
      ],
    },
    {
      id: 'finance',
      title: t('Financial center'),
      items: [
        {
          title: t('Top-up management'),
          url: '/reconciliation',
          financeSection: 'topups',
          configUrls: ['/system-settings/site'],
          requiredRole: ROLE.SUPER_ADMIN,
          icon: Wallet,
        },
        {
          title: t('Distributor settlements'),
          url: '/reconciliation',
          financeSection: 'settlements',
          icon: ReceiptText,
        },
        {
          title: t('Financial reports'),
          url: '/reconciliation',
          financeSection: 'reports',
          icon: FileChartColumn,
        },
        {
          title: t('Channel reconciliation'),
          url: '/reconciliation',
          financeSection: 'channels',
          icon: Scale,
        },
      ],
    },
  ]
}
