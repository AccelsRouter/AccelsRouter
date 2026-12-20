import type { TFunction } from 'i18next'
import {
  Activity,
  Box,
  Building2,
  ClipboardList,
  CreditCard,
  FileText,
  Gauge,
  FlaskConical,
  ListTodo,
  LayoutDashboard,
  MessageSquare,
  Handshake,
  Key,
  ListChecks,
  ReceiptText,
  ShieldCheck,
  Tags,
  User,
  Users,
  UsersRound,
  Wallet,
} from 'lucide-react'
import type { NavGroup, NavLink } from '@/components/layout/types'
import type { OrgSelf } from '@/features/organization-console/types'

// The sidebar and deep links use the same list. A missing or stale identity
// must not be treated as permission to manage other distributors.
export function distributorNavigation(
  t: TFunction,
  self: OrgSelf | null | undefined,
  member: boolean,
  organizationWallet = false
): NavGroup[] {
  const active =
    self?.status === 'active' && (!self.parent_paused || self.direct_wallet)
  const canSettle =
    self &&
    (self.can_view_earnings ??
      (!self.parent_reseller_id || self.direct_pay_enabled))
  const page = (
    tab: string,
    title: string,
    icon: NavLink['icon']
  ): NavLink => ({
    title,
    icon,
    url: '/organization',
    orgSearch: { view: 'reseller', tab },
  })
  const groups: NavGroup[] = [
    {
      id: 'home',
      title: t('Distributor workspace'),
      items: [
        { title: t('Overview'), url: '/dashboard/overview', icon: Activity },
      ],
    },
  ]
  if (active) {
    const business: NavLink[] = [
      page('customers', t('Customer management'), Users),
    ]
    if (!self.parent_reseller_id)
      business.push(page('network', t('Distributor management'), Handshake))
    business.push(page('pricing', t('Models & pricing'), Tags))
    groups.push(
      { id: 'business', title: t('Business management'), items: business },
      {
        id: 'api',
        title: t('API services'),
        items: [
          page('keys', t('API Keys'), Key),
          page('models', t('Available models'), Box),
          page('usage', t('Usage'), Gauge),
          page('records', t('Call Records'), FileText),
        ],
      }
    )
  }
  const finance: NavLink[] = []
  if (self) {
    finance.push(
      page('wallet', t('Business wallet'), Wallet),
      page('earnings', t('Earnings overview'), Activity),
      page('ledger', t('Transaction history'), ReceiptText)
    )
    if (canSettle)
      finance.push(page('settlements', t('Settlement management'), ListChecks))
  }
  const account: NavLink[] = [
    {
      title: organizationWallet
        ? t('Organization wallet')
        : t('Personal balance'),
      url: '/wallet',
      icon: CreditCard,
    },
  ]
  if (active) account.push(page('team', t('Team members'), UsersRound))
  if (self) account.push(page('audit', t('Audit Logs'), ClipboardList))
  if (member)
    account.push({
      title: t('My Organization'),
      url: '/organization',
      orgSearch: { view: 'org' },
      icon: Building2,
    })
  account.push(
    { title: t('Account settings'), url: '/profile', icon: User },
    { title: t('Security & Access'), url: '/security', icon: ShieldCheck }
  )
  groups.push(
    { id: 'finance', title: t('Financial center'), items: finance },
    { id: 'account', title: t('Account management'), items: account }
  )
  groups.push({
    id: 'tools',
    title: t('Tools'),
    items: [
      {
        title: t('More'),
        icon: LayoutDashboard,
        items: [
          {
            title: t('Dashboard'),
            url: '/dashboard/models',
            icon: LayoutDashboard,
          },
          { title: t('Playground'), url: '/playground', icon: FlaskConical },
          {
            title: t('Task Logs'),
            url: '/usage-logs/task',
            activeUrls: ['/usage-logs/drawing'],
            icon: ListTodo,
          },
          {
            title: t('Personal audit logs'),
            url: '/usage-logs/audit',
            icon: ClipboardList,
          },
        ],
      },
      { title: t('Chat'), icon: MessageSquare, type: 'chat-presets' },
    ],
  })
  return groups
}
