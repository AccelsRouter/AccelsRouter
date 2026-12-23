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
Organization admin types. Mirror the backend model.Organization and
model.OrgLedger JSON shapes (see model/organization.go).
*/
import type { OrgModelLimit } from '@/components/custom-org-model-limit-fields'

export type OrgType = 'enterprise' | 'reseller'
export type OrgStatus = 'active' | 'suspended'

// One organization tie of a platform user (admin user list).
export type UserOrgRelation = {
  kind: 'reseller_admin' | 'customer' | 'member'
  org_id: number
  org_name: string
  org_type: string
  role?: string
  reseller_org_id?: number
  reseller_org_name?: string
  // Wallet of the organization the user is an account of; it pays their calls.
  wallet_quota?: number
}

export type Organization = {
  distribution?: {
    ancestors?: { id: number; name: string }[]
    customers: number
    children: number
  }
  platform_quota?: number
  direct_wallet?: boolean
  platform_wallet?: boolean
  direct_quota?: number
  model_scope?: string
  config_version?: number
  manage_children?: boolean
  parent_paused?: boolean
  pending_percent?: number
  parent_reseller_id?: number
  id: number
  name: string
  type: OrgType
  status: OrgStatus
  wallet_quota: number
  price_group: string
  wholesale_ratio?: number
  wholesale_ratios?: Record<string, number>
  // Reseller: may open customers that top up their own wallet online.
  direct_pay_enabled?: boolean
  // Customer: 'direct' when it tops up its own wallet online.
  funding_mode?: string
  is_customer?: boolean
  allowed_models?: string
  bound_channel_names?: string[]
  owner_user_id: number
  owner_email?: string
  remark: string
  created_time: number
  updated_time: number
}

// Reseller upstream routing (admin-only; the reseller never sees channels).
export type ResellerRoutingRule = {
  model: string // exact model name, or a prefix for a model family
  channel_id: number
  priority: number
  weight: number
  exclusive?: boolean
}

export type ResellerRouting = {
  reseller_org_id: number
  channel_ids: number[]
  rules: ResellerRoutingRule[]
  fallback: boolean
  affinity_off: boolean
  updated_time?: number
  effective_models: string[]
  uncovered_models: string[]
}

export type ResellerRoutingChannel = {
  id: number
  name: string
  type: number
  status: number
  models: string[]
  // The channel's own platform priority/weight — the starting values of a new
  // matrix cell, and what a blank cell falls back to.
  priority: number
  weight: number
}

export type ResellerUpstreamOffer = {
  terms?: { source: string; discount_pct: number | null }[]
  channel_id: number
  channel_name: string
  channel_type: number
  channel_status: number
  supplier_id?: number
  supplier_name?: string
  supplier_grade?: string
  discount_pct?: number
  sources?: string[]
  source?: string
  variant?: string
  concurrency?: number
  rpm?: number
  tpm?: number
  prompt_retention?: string
  data_region?: string
  bound: boolean
  priority?: number
  weight?: number
  exclusive?: boolean
  model_missing?: boolean
}

export type ResellerModelCatalogItem = {
  model_name: string
  vendor: string
  quota_type: number
  billing_mode?: string
  is_task_plugin?: boolean
  endpoints?: string[]
  allowed: boolean
  wholesale_ratio?: number
  model_limit?: OrgModelLimit
  min_discount_pct?: number
  upstreams: ResellerUpstreamOffer[]
}

export type ResellerModelCatalog = {
  parent_name?: string
  inherited_models?: string[]
  route_models?: string[]
  effective_models?: string[]
  below_cost: number
  reseller_org_id: number
  bound_channels: number[]
  fallback: boolean
  affinity_off: boolean
  vendors: string[]
  models: ResellerModelCatalogItem[]
}

export type OrgLedgerEntry = {
  id: number
  from_org_id: number
  to_org_id: number
  quota: number
  type: string // purchase | allocate | revoke
  operator_id: number
  trade_no: string
  remark: string
  created_time: number
}

export type PagedResponse<T> = {
  items: T[]
  total: number
  page: number
  page_size: number
}

export type CreateOrgPayload = {
  name: string
  type: OrgType
  price_group: string
  owner_user_id: number
  remark: string
}

export type RoutingDraft = Pick<
  ResellerRouting,
  'channel_ids' | 'rules' | 'fallback' | 'affinity_off'
>
export type UpdateOrgPayload = {
  confirmed_sources?: Record<string, string[]>
  routing?: RoutingDraft
  model_scope?: string
  config_version?: number
  manage_children?: boolean
  parent_paused?: boolean
  pending_percent?: number
  name?: string
  price_group?: string
  status?: OrgStatus
  remark?: string
  wholesale_ratio?: number
  wholesale_ratios?: Record<string, number>
  allowed_models?: string[]
  model_limits?: Record<string, OrgModelLimit>
  direct_pay_enabled?: boolean
}

export type CreditOrgPayload = {
  expected?: number
  source?: 'grant' | 'direct'
  // add: wallet += quota; reduce: wallet -= quota (never below zero);
  // set: wallet = quota. The backend writes a purchase or debit ledger row.
  op: 'add' | 'reduce' | 'set' | 'classify'
  quota: number
  trade_no: string
  remark: string
}

// A JIT-provisioning email-domain mapping for an org. New users signing in
// with a matching email domain are auto-added to the org. Admin-managed.
// Mirrors GET /api/admin/organizations/:id/sso-domains.
export type SsoDomain = {
  id: number
  org_id: number
  domain: string
  provider: string
  created_time: number
}

export type SsoProvider = {
  slug: string
  name: string
}

export type OrgApplicationStatus = 'pending' | 'approved' | 'rejected'

// A self-service request to open an organization, awaiting admin review.
// Mirrors the item shape of GET /api/admin/organizations/applications.
export type OrgApplication = {
  id: number
  user_id: number
  type: OrgType | 'manage_children'
  org_name: string
  contact: string
  remark: string
  status: OrgApplicationStatus
  review_note: string
  org_id: number
  created_time: number
  processed_at: number
}
