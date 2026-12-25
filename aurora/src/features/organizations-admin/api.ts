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
Admin organization API client. Wraps /api/admin/organizations endpoints.
*/
import { api } from '@/lib/api'
import { createServerError } from '@/lib/server-error-message'
import type { OrgLog } from '@/features/organization-console/api'
import type {
  OrgAuditLog,
  OrgUsageReport,
} from '@/features/organization-console/types'
import type {
  CreateOrgPayload,
  CreditOrgPayload,
  Organization,
  OrgApplication,
  OrgLedgerEntry,
  PagedResponse,
  ResellerModelCatalog,
  ResellerRouting,
  ResellerRoutingChannel,
  ResellerRoutingRule,
  SsoDomain,
  SsoProvider,
  UpdateOrgPayload,
  UserOrgRelation,
} from './types'

type ApiResp<T> = {
  success: boolean
  message?: string
  data?: T
}

// Reseller upstream routing (admin-only; never surfaced to the reseller).
export async function getResellerRouting(
  orgId: number
): Promise<ResellerRouting> {
  const res = await api.get<ApiResp<ResellerRouting>>(
    `/api/admin/organizations/${orgId}/routing`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load upstream routing')
  return res.data.data
}

export async function setResellerRouting(
  orgId: number,
  payload: {
    config_version?: number
    channel_ids: number[]
    rules: ResellerRoutingRule[]
    fallback: boolean
    affinity_off: boolean
  }
): Promise<ResellerRouting> {
  const res = await api.put<ApiResp<ResellerRouting>>(
    `/api/admin/organizations/${orgId}/routing`,
    payload
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to save upstream routing')
  return res.data.data
}

export async function listResellerRoutingChannels(
  orgId: number
): Promise<ResellerRoutingChannel[]> {
  const res = await api.get<ApiResp<ResellerRoutingChannel[]>>(
    `/api/admin/organizations/${orgId}/routing/channels`
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to load channels')
  return res.data.data ?? []
}

export async function getResellerModelUpstreams(
  orgId: number
): Promise<ResellerModelCatalog> {
  const res = await api.get<ApiResp<ResellerModelCatalog>>(
    `/api/admin/organizations/${orgId}/model-upstreams`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load model upstreams')
  return res.data.data
}

export async function listOrganizations(params: {
  search?: string
  parent?: string
  state?: string
  page: number
  pageSize: number
  category?:
    | 'direct'
    | 'distributors'
    | 'enterprise'
    | 'customer'
    | 'primary'
    | 'secondary'
}): Promise<PagedResponse<Organization>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  if (params.search) qs.set('search', params.search)
  if (params.parent) qs.set('parent', params.parent)
  if (params.state) qs.set('state', params.state)
  if (params.category) qs.set('category', params.category)
  const res = await api.get<ApiResp<PagedResponse<Organization>>>(
    `/api/admin/organizations?${qs.toString()}`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load organizations')
  return res.data.data
}

export async function createOrganization(
  payload: CreateOrgPayload
): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    '/api/admin/organizations',
    payload
  )
  if (!res.data?.success)
    throw createServerError(res.data, 'Failed to create organization')
}

export async function updateOrganization(
  id: number,
  payload: UpdateOrgPayload
): Promise<void> {
  const res = await api.put<ApiResp<unknown>>(
    `/api/admin/organizations/${id}`,
    payload
  )
  if (!res.data?.success)
    throw createServerError(res.data, 'Failed to update organization')
}

export async function creditOrganization(
  id: number,
  payload: CreditOrgPayload
): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    `/api/admin/organizations/${id}/credit`,
    payload
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to credit organization')
}

export async function listOrgLedger(params: {
  id: number
  page: number
  pageSize: number
}): Promise<PagedResponse<OrgLedgerEntry>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<OrgLedgerEntry>>>(
    `/api/admin/organizations/${params.id}/ledger?${qs.toString()}`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load ledger')
  return res.data.data
}

export async function adminListOrgLogs(params: {
  id: number
  from?: number
  to?: number
  page: number
  pageSize: number
  customerId?: number
}): Promise<PagedResponse<OrgLog>> {
  const qs = new URLSearchParams()
  if (params.from != null) qs.set('from', String(params.from))
  if (params.to != null) qs.set('to', String(params.to))
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  if (params.customerId) qs.set('customer_id', String(params.customerId))
  const res = await api.get<ApiResp<PagedResponse<OrgLog>>>(
    `/api/admin/organizations/${params.id}/logs?${qs.toString()}`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load call records')
  return res.data.data
}

// A reseller org's downstream customers (id + name) for the per-customer filter.
export async function adminListOrgCustomers(
  id: number
): Promise<{ id: number; name: string }[]> {
  const res = await api.get<ApiResp<{ id: number; name: string }[]>>(
    `/api/admin/organizations/${id}/customers`
  )
  return res.data?.data ?? []
}

export async function adminListOrgAudit(params: {
  id: number
  page: number
  pageSize: number
}): Promise<PagedResponse<OrgAuditLog>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<OrgAuditLog>>>(
    `/api/admin/organizations/${params.id}/audit?${qs.toString()}`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load audit log')
  return res.data.data
}

// Platform-provisioned org membership: only a platform admin attaches a user
// to an org (org console cannot conscript arbitrary users). Fails if the user
// already belongs to any organization.
export async function attachOrgAccount(payload: {
  org_id: number
  user_id: number
  monthly_budget?: number
  registered_by?: string
}): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    '/api/admin/organizations/accounts',
    payload
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to attach account')
}

// --- Self-service application review ---

export async function listApplications(params: {
  status?: string
  type?: string
  page: number
  pageSize: number
}): Promise<PagedResponse<OrgApplication>> {
  const qs = new URLSearchParams()
  if (params.status) qs.set('status', params.status)
  if (params.type) qs.set('type', params.type)
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<OrgApplication>>>(
    `/api/admin/organizations/applications?${qs.toString()}`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load applications')
  return res.data.data
}

export async function reviewDistributorManagement(
  id: number,
  approve: boolean,
  note: string
): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    `/api/admin/organizations/applications/${id}/management-review`,
    { approve, note }
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Distributor operation unavailable')
}

export async function approveApplication(
  id: number,
  payload: {
    price_group?: string
    wholesale_ratios?: Record<string, number>
    note?: string
  }
): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    `/api/admin/organizations/applications/${id}/approve`,
    payload
  )
  if (!res.data?.success)
    throw createServerError(res.data, 'Failed to approve application')
}

// Available price/rate groups (admin) — names only, for the price-group picker.
export async function listGroups(): Promise<string[]> {
  const res = await api.get<ApiResp<string[]>>('/api/group/')
  return res.data?.data ?? []
}

export async function rejectApplication(
  id: number,
  payload: { note?: string }
): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    `/api/admin/organizations/applications/${id}/reject`,
    payload
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to reject application')
}

// --- SSO domain management (admin, per org) ---

export async function listSsoProviders(): Promise<SsoProvider[]> {
  const res = await api.get<ApiResp<SsoProvider[]>>(
    `/api/admin/organizations/sso-providers`
  )
  if (!res.data?.success) throw new Error(res.data?.message || 'Failed')
  return res.data.data ?? []
}

export async function listSsoDomains(orgId: number): Promise<SsoDomain[]> {
  const res = await api.get<ApiResp<SsoDomain[]>>(
    `/api/admin/organizations/${orgId}/sso-domains`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load SSO domains')
  return res.data.data
}

export async function addSsoDomain(
  orgId: number,
  domain: string,
  provider: string
): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    `/api/admin/organizations/${orgId}/sso-domains`,
    { domain, provider }
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to add SSO domain')
}

export async function deleteSsoDomain(
  orgId: number,
  domainId: number
): Promise<void> {
  const res = await api.delete<ApiResp<unknown>>(
    `/api/admin/organizations/${orgId}/sso-domains/${domainId}`
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to delete SSO domain')
}

// --- Usage reporting (admin, per org) ---

export async function getOrgUsage(
  orgId: number,
  from?: number,
  to?: number
): Promise<OrgUsageReport> {
  const qs = new URLSearchParams()
  if (from != null) qs.set('from', String(from))
  if (to != null) qs.set('to', String(to))
  const s = qs.toString()
  const res = await api.get<ApiResp<OrgUsageReport>>(
    `/api/admin/organizations/${orgId}/usage${s ? `?${s}` : ''}`
  )
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to load usage')
  return res.data.data
}

// Organization ties of the given users, keyed by user id (users without a
// tie are absent). Fork-only endpoint; the upstream user list is untouched.
export async function adminUserOrgRelations(
  ids: number[]
): Promise<Record<number, UserOrgRelation[]>> {
  if (ids.length === 0) return {}
  const res = await api.get<ApiResp<Record<number, UserOrgRelation[]>>>(
    `/api/admin/organizations/user-relations?ids=${ids.join(',')}`
  )
  return res.data?.data ?? {}
}

export type DistributionImpact = {
  source_prices?: Record<string, Record<string, [number, number]>>
  costs?: Record<
    string,
    {
      min: number | null
      max: number | null
      missing: boolean
      by_source?: Record<string, number>
    }
  >
  rates?: Record<string, number>
  sources?: Record<string, string[]>
  config_version: number
  models: string[]
  allowed: string[] | null
  selected: string[] | null
  routed: string[] | null
  below: string[] | null
  added: string[] | null
  removed: string[] | null
  prices: Record<string, [number, number]>
  repriced: string[] | null
  customers: number
  children: number
  limits: NonNullable<UpdateOrgPayload['model_limits']>
  parent_limits: UpdateOrgPayload['model_limits'] | null
}

export async function previewDistribution(
  id: number,
  body: UpdateOrgPayload & Partial<ResellerRouting> & { reset?: boolean }
) {
  const response = await api.post<ApiResp<DistributionImpact>>(
    `/api/admin/organizations/${id}/distribution-preview`,
    body
  )
  if (!response.data?.success || !response.data.data)
    throw new Error(
      response.data?.message || 'Distributor operation unavailable'
    )
  return response.data.data
}

export async function getDistributionAlerts() {
  const response = await api.get<ApiResp<Record<string, number>>>(
    '/api/admin/organizations/distribution-alerts'
  )
  if (!response.data?.success || !response.data.data)
    throw new Error(
      response.data?.message || 'Distributor operation unavailable'
    )
  return response.data.data
}
