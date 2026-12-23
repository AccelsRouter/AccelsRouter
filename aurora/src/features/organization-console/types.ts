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
Organization console types. Mirror the backend JSON shapes exposed by
controller/organization_console.go and organization_workspace.go.
*/
export type OrgType = 'enterprise' | 'reseller'
export type OrgStatus = 'active' | 'suspended'
export type AccountStatus = 'active' | 'suspended'

export type OrgSelf = {
  can_view_earnings?: boolean
  month?: {
    period: string
    sales: number
    cost: number
    commission: number
    fees: number
  }
  catalog?: string[]
  parent_paused?: boolean
  pending_percent?: number
  model_scope?: string
  pending_models?: Record<string, number>
  paid_credit?: number
  wallet_source?: 'grant' | 'direct' | 'legacy' | ''
  direct_wallet?: boolean
  grant_quota?: number
  config_version?: number
  parent_reseller_id?: number
  id: number
  name: string
  type: OrgType
  status: OrgStatus
  wallet_quota: number
  price_group: string
  // Reseller only: the wholesale ratio set by the platform (its cost basis and
  // the floor every customer discount must beat).
  wholesale_ratio?: number
  // Reseller only: per-model wholesale ratios (the per-model cost basis; each
  // customer discount for a model must be >= its wholesale ratio).
  wholesale_ratios?: Record<string, number>
  retail_floors?: Record<string, number>
  // Reseller only: the platform lets it open customers that top up their own
  // wallet online.
  direct_pay_enabled?: boolean
  // 'direct' when this organization tops up its own wallet online.
  funding_mode?: string
  is_owner: boolean
  // owner | admin | member — management tabs are owner/admin only.
  role?: string
  low_balance_threshold?: number
  effective_low_balance_threshold?: number
}

export type OrgAccount = {
  user_id: number
  email?: string
  relation: string // member | customer
  role: string // owner | admin | member
  monthly_budget: number // 0 = unlimited
  period_spend: number
  status: AccountStatus
  registered_by: string
}

export type OrgWorkspace = {
  id: number
  name: string
  status: AccountStatus
  monthly_budget: number
  period_spend: number
  created_time: number
}

export type OrgByokChannel = {
  channel_id: number
  name: string
  type: number
  models: string
  status: number
  key_masked: string
}

export type OrgLedgerEntry = {
  id: number
  from_org_id: number
  to_org_id: number
  from_org_name?: string
  to_org_name?: string
  quota: number
  type: string // purchase | allocate | revoke
  operator_id: number
  trade_no: string
  remark: string
  created_time: number
}

// One organization audit-log row. Mirrors model.OrgAuditLog. actor_user_id 0
// means the platform/system acted; otherwise it is the acting user's id.
// created_time is unix seconds.
export type OrgAuditLog = {
  id: number
  org_id: number
  actor_user_id: number
  action: string
  target: string
  detail: string
  created_time: number
  // Name of the organization, member or workspace the target points at.
  target_name?: string
}

export type PagedResponse<T> = {
  items: T[]
  total: number
  page: number
  page_size: number
}

export type OrgApplicationStatus = 'pending' | 'approved' | 'rejected'

// Self-service application to open an organization. Mirrors the object
// returned by GET /api/organization/apply/self.
export type OrgApplication = {
  id: number
  type: OrgType
  org_name: string
  status: OrgApplicationStatus
  review_note: string
  org_id: number
  created_time: number
  processed_at: number
}

export type ApplyResult = {
  status: 'pending' | 'approved'
  auto_approved: boolean
  org_id?: number
}

// provisioned: the platform opened the account on invite; the person still
// has to set a password through the activation link (7 days).
export type InvitationStatus =
  | 'pending'
  | 'provisioned'
  | 'accepted'
  | 'revoked'

export type OrgInvitation = {
  id: number
  code: string
  relation: string // member | customer
  role: string // member | admin
  monthly_budget: number
  invited_email: string
  invited_user_id?: number
  invited_username?: string
  status: InvitationStatus
  expires_at: number
  accepted_user_id: number
  created_time: number
}

// Public preview of an invitation code, shown to the invited user before
// they consent to joining. Mirrors GET /api/organization/invitations/preview.
export type InvitationPreview = {
  org_name: string
  org_type: OrgType
  // Set when the organization is a distributor's customer: that distributor.
  reseller_name?: string
  relation: string
  role: string
  expires_at: number
  // The address or user the invitation is scoped to; only this account may accept.
  invited_email: string
  invited_user_id?: number
  invited_username?: string
}

// One row of a usage breakdown (by workspace, model, or member). Mirrors the
// Bucket shape returned inside the usage report.
export type UsageBucket = {
  key: string
  quota: number
  requests: number
  prompt_tokens: number
  completion_tokens: number
  retail_quota?: number
  // Reseller aggregate only: the reseller's cost = standard × wholesale ratio.
  cost_quota?: number
}

// Aggregated usage report for an organization over a time window. Mirrors
// GET /api/organization/usage (and the admin equivalent).
export type OrgUsageReport = {
  org_id: number
  from: number
  to: number
  total_quota: number
  total_requests: number
  total_prompt_tokens: number
  total_completion_tokens: number
  by_workspace: UsageBucket[]
  by_model: UsageBucket[]
  by_member: UsageBucket[]
  total_retail_quota?: number
  // Reseller aggregate only: total cost = sum of standard × wholesale.
  total_cost_quota?: number
}

// A downstream customer organization managed by a reseller. `org` is the
// customer's org record; `net_allocated` is the running total the reseller has
// allocated to it minus what has been revoked. Mirrors GET
// /api/organization/customers.
export type ResellerCustomerOrg = {
  id: number
  name: string
  type: OrgType
  status: OrgStatus
  wallet_quota: number
  price_group: string
  // 'direct': the customer tops up its own wallet online; the balance is its
  // own money, so the distributor neither allocates to it nor reclaims from it.
  funding_mode?: string
  created_time: number
}

export type ResellerCustomer = {
  org: ResellerCustomerOrg
  net_allocated: number
  // Email of the customer's operator (invited admin), for reseller contact.
  owner_email?: string
  // Accounts in the customer org: its operator and the members it added.
  members?: number
  // What the customer can call, each with the distributor's discount on it
  // as a ratio of the list price (0.85 is 15% off, 1 is list price).
  models?: { name: string; discount: number }[] | null
}

// A JIT-provisioning email-domain mapping. New members whose email matches an
// org's domain are auto-added on login. Managed by the platform admin only.
export type SsoDomain = {
  id: number
  org_id: number
  domain: string
  provider: string
  created_time: number
}
