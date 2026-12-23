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
Organization console API client. Wraps /api/organization/* endpoints used
by an org owner/admin to manage their own organization.
*/
import { api } from '@/lib/api'
import { getServerMessage } from '@/lib/server-error-message'
import type { OrgModelLimit } from '@/components/custom-org-model-limit-fields'
import type {
  AcquiringFeeSchedule,
  SettlementAdjustmentType,
} from '@/features/reconciliation/finance-api'
import type {
  ApplyResult,
  InvitationPreview,
  OrgAccount,
  OrgApplication,
  OrgAuditLog,
  OrgByokChannel,
  OrgInvitation,
  OrgLedgerEntry,
  OrgSelf,
  OrgType,
  OrgUsageReport,
  OrgWorkspace,
  PagedResponse,
  ResellerCustomer,
  ResellerCustomerOrg,
  SsoDomain,
  InvitationStatus,
} from './types'

type ApiResp<T> = {
  success: boolean
  message?: string
  data?: T
}

// A refusal's text in the reader's language where the server sent a
// translatable message, otherwise as the server wrote it.
function unwrap<T>(res: { data?: ApiResp<T> }, fallback: string): T {
  if (!res.data?.success || res.data.data == null)
    throw new Error(getServerMessage(res.data) || fallback)
  return res.data.data
}

function assertOk(res: { data?: ApiResp<unknown> }, fallback: string): void {
  if (!res.data?.success)
    throw new Error(getServerMessage(res.data) || fallback)
}

// Returns null when the caller does not manage an organization (backend
// responds with a business error / non-2xx, e.g. "organization not found").
// Both are treated as "no console" rather than surfaced as an error.
export async function getOrgSelf(): Promise<OrgSelf | null> {
  try {
    const res = await api.get<ApiResp<OrgSelf>>('/api/organization/self', {
      skipErrorHandler: true,
      skipBusinessError: true,
    })
    if (!res.data?.success || !res.data.data) return null
    return res.data.data
  } catch {
    return null
  }
}

// Reseller-scoped variants. The reseller admin is decoupled from the paying
// OrgAccount, so its console reads the reseller org and ledger through
// dedicated endpoints resolved via the reseller-admin link.
export type OrgContext = {
  parent_reseller_id?: number
  is_org_member: boolean
  is_reseller_admin: boolean
  is_reseller_customer: boolean
  // Any reseller party (admin, reseller-org member or reseller customer) is
  // barred from BYOK, so the UI hides that entry for them.
  is_reseller_party: boolean
  org_type: string
  // 'direct' when the organization pays the platform itself: its wallet is
  // topped up online, by its owner and admins (can_top_up_org).
  org_funding_mode: string
  can_top_up_org: boolean
  // White-label brand a reseller customer sees in place of the platform brand.
  brand_name: string
  brand_logo: string
  // The distributor the organization is a customer of, as that distributor
  // names itself (its brand, else its organization name); '' otherwise.
  reseller_name: string
}

const EMPTY_ORG_CONTEXT: OrgContext = {
  is_org_member: false,
  is_reseller_admin: false,
  is_reseller_customer: false,
  is_reseller_party: false,
  org_type: '',
  org_funding_mode: '',
  can_top_up_org: false,
  brand_name: '',
  brand_logo: '',
  reseller_name: '',
}

export async function getOrgContext(): Promise<OrgContext> {
  try {
    const res = await api.get<ApiResp<OrgContext>>(
      '/api/organization/context',
      {
        skipErrorHandler: true,
        skipBusinessError: true,
      }
    )
    return { ...EMPTY_ORG_CONTEXT, ...(res.data?.data ?? {}) }
  } catch {
    return EMPTY_ORG_CONTEXT
  }
}

export type ResellerBrand = {
  brand_name: string
  brand_logo: string
}

export async function getResellerBrand(): Promise<ResellerBrand> {
  const res = await api.get<ApiResp<ResellerBrand>>('/api/reseller/brand')
  return res.data?.data ?? { brand_name: '', brand_logo: '' }
}

export async function setResellerBrand(
  brand: ResellerBrand
): Promise<ResellerBrand> {
  const res = await api.put<ApiResp<ResellerBrand>>(
    '/api/reseller/brand',
    brand
  )
  return res.data?.data ?? brand
}

export async function getResellerSelf(): Promise<OrgSelf | null> {
  try {
    const res = await api.get<ApiResp<OrgSelf>>(
      '/api/organization/reseller/self',
      { skipErrorHandler: true, skipBusinessError: true }
    )
    if (!res.data?.success || !res.data.data) return null
    return res.data.data
  } catch {
    return null
  }
}

export type ResellerWallet = {
  wallet_quota: number
  wholesale_ratio: number
  personal_quota: number
}

export async function getResellerWallet(): Promise<ResellerWallet> {
  const res = await api.get<ApiResp<ResellerWallet>>('/api/reseller/wallet')
  return unwrap(res, 'Failed to load wallet')
}

export async function purchaseResellerCredit(
  quota: number,
  request_id: string
): Promise<{ quota: number; cost: number; wallet_quota: number }> {
  const res = await api.post<
    ApiResp<{ quota: number; cost: number; wallet_quota: number }>
  >('/api/reseller/wallet/purchase', { quota, request_id })
  return unwrap(res, 'Failed to purchase credit')
}

export type CustomerInvitation = {
  id: number
  code: string
  invited_email: string
  status: InvitationStatus
  role: string
  expires_at: number
  created_time: number
}

export type OrgLog = {
  id: number
  // Log type: 2 = consume (success), 5 = error (failed, e.g. model not allowed).
  type?: number
  created_at: number
  model_name: string
  token_name: string
  username: string
  prompt_tokens: number
  completion_tokens: number
  quota: number
  // Discounted price actually charged to the org wallet (reseller customers).
  retail_quota?: number
  // Discount ratio the row was billed with (0,1); shown as the discount %.
  retail_ratio?: number
  // What a customer's call cost the reseller and the wholesale ratio it was
  // billed with. Only in the reseller's and the platform admin's views.
  cost_quota?: number
  cost_ratio?: number
  content: string
  // Customer org name — set only in a reseller's aggregated call log (rows span
  // multiple customers); empty in single-org views.
  customer_name?: string
  // Per-request details rendered by the shared log details dialog. The server
  // strips every upstream field (channel, upstream request id, admin_info)
  // before these rows leave it.
  use_time?: number
  is_stream?: boolean
  group?: string
  ip?: string
  other?: string
  request_id?: string
  token_id?: number
  user_id?: number
}

function orgLogsQuery(page: number, pageSize: number): string {
  const qs = new URLSearchParams()
  qs.set('p', String(page))
  qs.set('page_size', String(pageSize))
  return qs.toString()
}

export async function listOrgLogs(params: {
  page: number
  pageSize: number
  from?: number
  to?: number
}): Promise<PagedResponse<OrgLog>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  if (params.from != null) qs.set('from', String(params.from))
  if (params.to != null) qs.set('to', String(params.to))
  const res = await api.get<ApiResp<PagedResponse<OrgLog>>>(
    `/api/organization/logs?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load call records')
}

export async function listCustomerLogs(
  customerId: number,
  params: { page: number; pageSize: number },
  from?: number,
  to?: number
): Promise<PagedResponse<OrgLog>> {
  const qs = new URLSearchParams(orgLogsQuery(params.page, params.pageSize))
  if (from != null) qs.set('from', String(from))
  if (to != null) qs.set('to', String(to))
  const res = await api.get<ApiResp<PagedResponse<OrgLog>>>(
    `/api/reseller/customers/${customerId}/logs?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load call records')
}

export type CustomerInviteResult = {
  code: string
  invited_email: string
  invited_user_id?: number
  invited_username?: string
  expires_at: number
  emailed: boolean
  // true = the account was opened on the spot and `code` is an activation
  // link; false = a registered account got a consent (join) invitation.
  provisioned: boolean
}

export async function inviteCustomerOwner(
  customerId: number,
  email: string
): Promise<CustomerInviteResult> {
  const res = await api.post<ApiResp<CustomerInviteResult>>(
    `/api/reseller/customers/${customerId}/invitations`,
    { email }
  )
  return unwrap(res, 'Failed to send invitation')
}

// Renews a provisioned invitation's activation link (new 7-day window) and
// mails it again.
export async function resendCustomerInvitation(
  customerId: number,
  invId: number
): Promise<CustomerInviteResult> {
  const res = await api.post<ApiResp<CustomerInviteResult>>(
    `/api/reseller/customers/${customerId}/invitations/${invId}/resend`
  )
  return unwrap(res, 'Failed to resend invitation')
}

export async function listCustomerInvitations(
  customerId: number
): Promise<CustomerInvitation[]> {
  const res = await api.get<ApiResp<CustomerInvitation[]>>(
    `/api/reseller/customers/${customerId}/invitations`
  )
  return unwrap(res, 'Failed to load invitations') ?? []
}

export type CustomerModels = {
  retail_floors?: Record<string, number>
  allowed: string[]
  catalog: string[]
  // Platform-set offerable tokens for the reseller (names or prefixes); empty = whole group.
  offerable: string[]
  model_limits?: Record<string, OrgModelLimit>
  parent_model_limits?: Record<string, OrgModelLimit>
  reseller_model_limits?: Record<string, OrgModelLimit>
}

export async function getCustomerModels(
  customerId: number
): Promise<CustomerModels> {
  const res = await api.get<ApiResp<CustomerModels>>(
    `/api/reseller/customers/${customerId}/models`
  )
  const data = unwrap(res, 'Failed to load models')
  return {
    allowed: data.allowed ?? [],
    catalog: data.catalog ?? [],
    offerable: data.offerable ?? [],
    retail_floors: data.retail_floors,
    model_limits: data.model_limits,
    parent_model_limits: data.parent_model_limits,
    reseller_model_limits: data.reseller_model_limits,
  }
}

export async function getCustomerPricing(
  customerId: number
): Promise<Record<string, number>> {
  const res = await api.get<ApiResp<{ discounts: Record<string, number> }>>(
    `/api/reseller/customers/${customerId}/pricing`
  )
  return unwrap(res, 'Failed to load pricing').discounts ?? {}
}

// Models + retail discounts saved as ONE validated, atomic offer: the discount
// floors are judged against the models being assigned, and there is no
// half-saved state where the models changed but the pricing was rejected.
export async function setCustomerOffer(
  customerId: number,
  offer: {
    models: string[]
    discounts: Record<string, number>
    model_limits?: Record<string, OrgModelLimit>
  }
): Promise<void> {
  const res = await api.put<ApiResp<unknown>>(
    `/api/reseller/customers/${customerId}/offer`,
    offer
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to save models and pricing')
}

// The caller removes itself from its organization (owner refused by the
// backend). Keys it created stay on its own account.
export async function leaveMyOrganization(): Promise<void> {
  const res = await api.post<ApiResp<unknown>>('/api/organization/leave')
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to leave organization')
}

// Ends the relationship with a customer whose allowance is already zero:
// unlinks it, disables its keys and suspends its org.
// The owner of a customer that tops up its own wallet takes it out from under
// its distributor; it becomes the platform's own client.
export async function leaveMyReseller(): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    '/api/organization/reseller/leave'
  )
  assertOk(res, 'Failed to leave the distributor')
}

export async function removeCustomer(customerId: number): Promise<void> {
  const res = await api.delete<ApiResp<unknown>>(
    `/api/reseller/customers/${customerId}`
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to remove customer')
}

export async function revokeCustomerInvitation(
  customerId: number,
  invId: number
): Promise<void> {
  const res = await api.delete<ApiResp<unknown>>(
    `/api/reseller/customers/${customerId}/invitations/${invId}`
  )
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to revoke invitation')
}

export async function listResellerLedger(params: {
  page: number
  pageSize: number
}): Promise<PagedResponse<OrgLedgerEntry>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<OrgLedgerEntry>>>(
    `/api/organization/reseller/ledger?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load ledger')
}

export async function listOrgAccounts(): Promise<OrgAccount[]> {
  const res = await api.get<ApiResp<OrgAccount[]>>('/api/organization/accounts')
  return unwrap(res, 'Failed to load accounts')
}

export async function updateOrgAccount(
  userId: number,
  payload: { monthly_budget?: number; status?: string; role?: string }
): Promise<void> {
  const res = await api.put<ApiResp<unknown>>(
    `/api/organization/accounts/${userId}`,
    payload
  )
  assertOk(res, 'Failed to update account')
}

export async function removeOrgAccount(userId: number): Promise<void> {
  const res = await api.delete<ApiResp<unknown>>(
    `/api/organization/accounts/${userId}`
  )
  assertOk(res, 'Failed to remove account')
}

export async function listOrgWorkspaces(): Promise<OrgWorkspace[]> {
  const res = await api.get<ApiResp<OrgWorkspace[]>>(
    '/api/organization/workspaces'
  )
  return unwrap(res, 'Failed to load workspaces')
}

export async function createOrgWorkspace(payload: {
  name: string
  monthly_budget?: number
}): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    '/api/organization/workspaces',
    payload
  )
  assertOk(res, 'Failed to create workspace')
}

export async function updateOrgWorkspace(
  id: number,
  payload: { name?: string; monthly_budget?: number; status?: string }
): Promise<void> {
  const res = await api.put<ApiResp<unknown>>(
    `/api/organization/workspaces/${id}`,
    payload
  )
  assertOk(res, 'Failed to update workspace')
}

export async function deleteOrgWorkspace(id: number): Promise<void> {
  const res = await api.delete<ApiResp<unknown>>(
    `/api/organization/workspaces/${id}`
  )
  assertOk(res, 'Failed to delete workspace')
}

export async function bindWorkspaceToken(
  id: number,
  tokenId: number
): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    `/api/organization/workspaces/${id}/tokens`,
    { token_id: tokenId }
  )
  assertOk(res, 'Failed to bind token')
}

export async function createWorkspaceKey(
  id: number,
  payload: { name: string; unlimited_quota: boolean; remain_quota: number }
): Promise<{ key: string; token_id: number }> {
  const res = await api.post<ApiResp<{ key: string; token_id: number }>>(
    `/api/organization/workspaces/${id}/keys`,
    payload
  )
  return unwrap(res, 'Failed to create key')
}

export type WorkspaceKey = {
  token_id: number
  name: string
  status: number
  key_masked: string
  unlimited_quota: boolean
  remain_quota: number
  created_time: number
}

export async function listWorkspaceKeys(id: number): Promise<WorkspaceKey[]> {
  const res = await api.get<ApiResp<WorkspaceKey[]>>(
    `/api/organization/workspaces/${id}/keys`
  )
  return unwrap(res, 'Failed to load keys') ?? []
}

export async function listOrgByok(): Promise<OrgByokChannel[]> {
  const res = await api.get<ApiResp<OrgByokChannel[]>>('/api/organization/byok')
  return unwrap(res, 'Failed to load BYOK channels')
}

export async function createOrgByok(payload: {
  name: string
  type: number
  key: string
  base_url: string
  models: string
}): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    '/api/organization/byok',
    payload
  )
  assertOk(res, 'Failed to create BYOK channel')
}

export async function deleteOrgByok(channelId: number): Promise<void> {
  const res = await api.delete<ApiResp<unknown>>(
    `/api/organization/byok/${channelId}`
  )
  assertOk(res, 'Failed to delete BYOK channel')
}

export async function listOrgLedger(params: {
  page: number
  pageSize: number
}): Promise<PagedResponse<OrgLedgerEntry>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<OrgLedgerEntry>>>(
    `/api/organization/ledger?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load ledger')
}

export async function listOrgAudit(params: {
  page: number
  pageSize: number
}): Promise<PagedResponse<OrgAuditLog>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<OrgAuditLog>>>(
    `/api/organization/audit?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load audit log')
}

export type OrgApiKey = {
  token_id: number
  name: string
  status: number
  key_masked: string
  unlimited_quota: boolean
  remain_quota: number
  used_quota: number
  expired_time: number // -1 = never
  model_limits_enabled: boolean
  model_limits: string[]
  created_time: number
  // Who minted the key (email or username). Org-scoped consoles (reseller)
  // show it because every admin sees every key.
  created_by?: string
}

// OrgKeyPatch is the create/update payload: every limit optional (absent =
// unlimited / never / all models on create; unchanged on update).
export type OrgKeyPatch = {
  name?: string
  unlimited_quota?: boolean
  remain_quota?: number
  expired_time?: number
  model_limits_enabled?: boolean
  model_limits?: string[]
  status?: number
}

// OrgKeysApi is the endpoint set a key console operates on: the enterprise
// member console and the reseller console share one panel over two paths.
export type OrgKeysApi = {
  list: () => Promise<OrgApiKey[]>
  create: (patch: OrgKeyPatch) => Promise<{ key: string }>
  update: (tokenId: number, patch: OrgKeyPatch) => Promise<void>
  remove: (tokenId: number) => Promise<void>
  reveal: (tokenId: number) => Promise<string>
  // Models a key of this org may be limited to (the org's callable catalog).
  models: () => Promise<string[]>
}

// orgKeysApiFor builds the endpoint set over one base path.
function orgKeysApiFor(base: string): OrgKeysApi {
  return {
    list: async () => {
      const res = await api.get<ApiResp<OrgApiKey[]>>(base)
      return res.data?.data ?? []
    },
    create: async (patch) => {
      const res = await api.post<ApiResp<{ token_id: number; key: string }>>(
        base,
        patch
      )
      return unwrap(res, 'Failed to create API key')
    },
    update: async (tokenId, patch) => {
      const res = await api.put<ApiResp<null>>(`${base}/${tokenId}`, patch)
      if (!res.data?.success)
        throw new Error(res.data?.message || 'Failed to update API key')
    },
    remove: async (tokenId) => {
      const res = await api.delete<ApiResp<null>>(`${base}/${tokenId}`)
      if (!res.data?.success)
        throw new Error(res.data?.message || 'Failed to delete API key')
    },
    reveal: async (tokenId) => {
      const res = await api.post<ApiResp<{ key: string }>>(
        `${base}/${tokenId}/key`
      )
      return unwrap(res, 'Failed to reveal API key').key
    },
    models: async () => {
      const res = await api.get<ApiResp<string[]>>(`${base}/models`)
      return res.data?.data ?? []
    },
  }
}

// Enterprise / customer member keys: bound to the member's org, billed from
// the org wallet; each member sees only the keys they created.
export const myOrgKeysApi: OrgKeysApi = orgKeysApiFor('/api/organization/keys')

// Reseller-owned keys: bound to the reseller org, billed from the reseller
// wallet at wholesale, routed through the reseller's upstreams.
export const resellerKeysApi: OrgKeysApi = orgKeysApiFor('/api/reseller/keys')

export async function listResellerAudit(params: {
  page: number
  pageSize: number
}): Promise<PagedResponse<OrgAuditLog>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<OrgAuditLog>>>(
    `/api/reseller/audit?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load audit log')
}

export async function allocateQuota(payload: {
  to_org_id: number
  quota: number
  remark: string
}): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    '/api/organization/allocate',
    payload
  )
  assertOk(res, 'Failed to allocate quota')
}

export async function revokeQuota(payload: {
  to_org_id: number
  quota: number
  remark: string
}): Promise<void> {
  const res = await api.post<ApiResp<unknown>>(
    '/api/organization/revoke',
    payload
  )
  assertOk(res, 'Failed to revoke quota')
}

// --- Self-service onboarding (any authenticated user) ---

export async function applyForOrg(payload: {
  type: OrgType
  org_name: string
  contact: string
  remark: string
}): Promise<ApplyResult> {
  const res = await api.post<ApiResp<ApplyResult>>(
    '/api/organization/apply',
    payload
  )
  return unwrap(res, 'Failed to submit application')
}

// Returns the caller's latest application, or null when they never applied.
// A successful response with a null payload is a valid "no application" state.
export async function getSelfApplication(): Promise<OrgApplication | null> {
  const res = await api.get<ApiResp<OrgApplication | null>>(
    '/api/organization/apply/self',
    { skipErrorHandler: true, skipBusinessError: true }
  )
  if (!res.data?.success) return null
  return res.data.data ?? null
}

export async function previewInvitation(
  code: string
): Promise<InvitationPreview> {
  const res = await api.get<ApiResp<InvitationPreview>>(
    `/api/organization/invitations/preview?code=${encodeURIComponent(code)}`,
    { skipErrorHandler: true, skipBusinessError: true }
  )
  return unwrap(res, 'This invitation is invalid or has expired.')
}

export async function acceptInvitation(
  code: string
): Promise<{ org_id: number }> {
  const res = await api.post<ApiResp<{ org_id: number }>>(
    '/api/organization/invitations/accept',
    { code }
  )
  return unwrap(res, 'Failed to accept invitation')
}

// --- Org console invitations (owner/admin of the caller's org) ---

export async function listInvitations(): Promise<OrgInvitation[]> {
  const res = await api.get<ApiResp<OrgInvitation[]>>(
    '/api/organization/invitations'
  )
  return unwrap(res, 'Failed to load invitations')
}

export async function createInvitation(payload: {
  relation?: string
  role?: string
  monthly_budget?: number
  invited_email?: string
  invited_username?: string
  invited_user_id?: number
  invitee?: string
}): Promise<CustomerInviteResult> {
  const res = await api.post<ApiResp<CustomerInviteResult>>(
    '/api/organization/invitations',
    payload
  )
  return unwrap(res, 'Failed to create invitation')
}

// Renews a provisioned member invitation's activation link (new 7-day
// window) and mails it again.
export async function resendInvitation(
  id: number
): Promise<CustomerInviteResult> {
  const res = await api.post<ApiResp<CustomerInviteResult>>(
    `/api/organization/invitations/${id}/resend`
  )
  return unwrap(res, 'Failed to resend invitation')
}

export async function revokeInvitation(id: number): Promise<void> {
  const res = await api.delete<ApiResp<unknown>>(
    `/api/organization/invitations/${id}`
  )
  assertOk(res, 'Failed to revoke invitation')
}

// --- Usage reporting (caller's own org) ---

// from/to are unix seconds; omit both to let the backend default to the
// last 30 days.
function usageRangeQuery(from?: number, to?: number): string {
  const qs = new URLSearchParams()
  if (from != null) qs.set('from', String(from))
  if (to != null) qs.set('to', String(to))
  const s = qs.toString()
  return s ? `?${s}` : ''
}

export async function getOrgUsage(
  from?: number,
  to?: number
): Promise<OrgUsageReport> {
  const res = await api.get<ApiResp<OrgUsageReport>>(
    `/api/organization/usage${usageRangeQuery(from, to)}`
  )
  return unwrap(res, 'Failed to load usage')
}

// A reseller's aggregated usage across its own customers (per-customer +
// merged by model/member).
export async function getResellerUsage(
  from?: number,
  to?: number
): Promise<OrgUsageReport> {
  const res = await api.get<ApiResp<OrgUsageReport>>(
    `/api/organization/reseller/usage${usageRangeQuery(from, to)}`
  )
  return unwrap(res, 'Failed to load usage')
}

// Downloads the usage report as CSV via the Bearer-authenticated api client
// (cookie session was removed, so a plain anchor would not authenticate),
// then triggers a browser download.
export async function exportOrgUsage(
  from?: number,
  to?: number
): Promise<void> {
  const res = await api.get(
    `/api/organization/usage/export${usageRangeQuery(from, to)}`,
    { responseType: 'blob', skipErrorHandler: true }
  )
  const blob = new Blob([res.data as BlobPart], {
    type: 'text/csv;charset=utf-8',
  })
  const url = window.URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `org_usage_${Date.now()}.csv`
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.URL.revokeObjectURL(url)
}

// Download a CSV the backend streams (auth via axios, so a plain anchor would
// not authenticate); reused by the per-request call-record exports.
async function downloadFile(
  url: string,
  filename: string,
  type = 'text/csv;charset=utf-8'
): Promise<void> {
  const res = await api.get(url, {
    responseType: 'blob',
    skipErrorHandler: true,
  })
  if (res.data instanceof Blob && res.data.type.includes('json')) {
    const response = JSON.parse(await res.data.text())
    throw new Error(response.message || 'Export failed')
  }
  const blob = new Blob([res.data as BlobPart], { type })
  const objUrl = window.URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = objUrl
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.URL.revokeObjectURL(objUrl)
}

export async function exportDistributorStatement(range?: {
  from: string
  to: string
}) {
  const query = range ? '?' + new URLSearchParams(range).toString() : ''
  await downloadFile(
    '/api/reseller/settlements/export' + query,
    range ? 'earnings.csv' : 'settlements.csv'
  )
}

// Every customer of the distributor in one spreadsheet: funding, owner,
// balance, what it has paid, and a row for each model it can call with the
// discount on it.
export async function exportCustomers(): Promise<void> {
  await downloadFile(
    '/api/reseller/customers/export',
    `customers_${Date.now()}.xlsx`,
    'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
  )
}

export async function exportCustomerLogs(
  orgId: number,
  from?: number,
  to?: number
): Promise<void> {
  await downloadFile(
    `/api/reseller/customers/${orgId}/logs/export${usageRangeQuery(from, to)}`,
    `call_records_${orgId}_${Date.now()}.csv`
  )
}

export async function exportMyOrgLogs(
  from?: number,
  to?: number
): Promise<void> {
  await downloadFile(
    `/api/organization/logs/export${usageRangeQuery(from, to)}`,
    `call_records_${Date.now()}.csv`
  )
}

export async function exportAdminOrgLogs(
  orgId: number,
  from?: number,
  to?: number,
  customerId?: number
): Promise<void> {
  let url = `/api/admin/organizations/${orgId}/logs/export${usageRangeQuery(from, to)}`
  if (customerId)
    url += `${url.includes('?') ? '&' : '?'}customer_id=${customerId}`
  await downloadFile(url, `call_records_${orgId}_${Date.now()}.csv`)
}

// A reseller's own aggregated call records (across its customers, or one when
// customerId is set).
export async function listResellerLogs(params: {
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
    `/api/organization/reseller/logs?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load call records')
}

export async function exportResellerLogs(
  from?: number,
  to?: number,
  customerId?: number
): Promise<void> {
  let url = `/api/organization/reseller/logs/export${usageRangeQuery(from, to)}`
  if (customerId)
    url += `${url.includes('?') ? '&' : '?'}customer_id=${customerId}`
  await downloadFile(url, `call_records_${Date.now()}.csv`)
}

// --- Reseller downstream customers ---

export async function listCustomers(): Promise<ResellerCustomer[]> {
  const res = await api.get<ApiResp<ResellerCustomer[]>>(
    '/api/organization/customers'
  )
  return unwrap(res, 'Failed to load customers')
}

export type CreateCustomerResult = {
  customer: ResellerCustomerOrg
  // Present when owner_email was given and the invite went through.
  invite?: CustomerInviteResult
  // Present when the org was created but the invite failed (retry from the
  // customer's invite dialog).
  invite_error?: string
}

export async function createCustomer(payload: {
  name: string
  price_group: string
  initial_quota: number
  // 'direct': the customer tops up its own wallet online and takes no
  // allocation. Left out for a customer the distributor allocates to.
  funding_mode?: 'direct'
  owner_email?: string
}): Promise<CreateCustomerResult> {
  const res = await api.post<ApiResp<CreateCustomerResult>>(
    '/api/organization/customers',
    payload
  )
  return unwrap(res, 'Failed to create customer')
}

export async function getCustomerUsage(
  id: number,
  from?: number,
  to?: number
): Promise<OrgUsageReport> {
  const res = await api.get<ApiResp<OrgUsageReport>>(
    `/api/organization/customers/${id}/usage${usageRangeQuery(from, to)}`
  )
  return unwrap(res, 'Failed to load customer usage')
}

// Read-only for the org: the platform admin manages these domain mappings.
export async function listOrgSsoDomains(): Promise<SsoDomain[]> {
  const res = await api.get<ApiResp<SsoDomain[]>>(
    '/api/organization/sso-domains'
  )
  return unwrap(res, 'Failed to load SSO domains')
}

// An online payment a self-funded customer made into its own wallet, as its
// distributor sees it.
export type CustomerTopUp = {
  amount: number
  money: number
  payment_method: string
  status: string
  create_time: number
  complete_time: number
}

export async function listCustomerTopUps(
  customerId: number,
  params: { page: number; pageSize: number }
): Promise<PagedResponse<CustomerTopUp>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<CustomerTopUp>>>(
    `/api/reseller/customers/${customerId}/topups?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load payments')
}

// --- Commission on customers that top up directly ---

export type ResellerEarnings = {
  // Commission of months not closed yet.
  accruing: number
  // Closed but kept back while a card payment can still be charged back.
  held: number
  payable: number
  adjustments: number
  // What the next payout settles: payable plus adjustments.
  due: number
  paid: number
  // What a customer's top-up costs the reseller, by payment channel.
  acquiring_fees: AcquiringFeeSchedule
}

export type ResellerSettlementItem = {
  id: number
  period: string
  customer_org_id: number
  customer_name?: string
  charged_quota: number
  cost_quota: number
  commission_quota: number
  release_at: number
  held_quota: number
  payable_quota: number
  paid_quota: number
  status: 'held' | 'payable' | 'paid' | 'mixed'
}

export type ResellerSettlementAdjustment = {
  id: number
  customer_name?: string
  customer_org_id: number
  type: SettlementAdjustmentType
  period: string
  quota: number
  remark: string
  created_time: number
}

export type ResellerPayoutRow = {
  id: number
  quota: number
  money: number
  currency: string
  method: 'bank' | 'crypto' | 'wallet_debit'
  reference: string
  invoice_no: string
  paid_time: number
}

// One payment a customer made into its own wallet, and what it cost the
// reseller in processing fee.
export type ResellerCustomerPayment = {
  trade_no: string
  customer_org_id: number
  customer_name: string
  provider: string
  quota: number
  fee: number
  fee_returned: boolean
  reversed: boolean
  created_time: number
}

export async function listResellerCustomerPayments(params: {
  page: number
  pageSize: number
}): Promise<PagedResponse<ResellerCustomerPayment>> {
  const qs = new URLSearchParams()
  qs.set('p', String(params.page))
  qs.set('page_size', String(params.pageSize))
  const res = await api.get<ApiResp<PagedResponse<ResellerCustomerPayment>>>(
    `/api/reseller/customer-payments?${qs.toString()}`
  )
  return unwrap(res, 'Failed to load payments')
}

export async function getResellerEarnings(): Promise<ResellerEarnings> {
  const res = await api.get<ApiResp<ResellerEarnings>>('/api/reseller/earnings')
  return unwrap(res, 'Failed to load earnings')
}

async function resellerPage<T>(
  path: string,
  page: number
): Promise<PagedResponse<T>> {
  const res = await api.get<ApiResp<PagedResponse<T>>>(
    `${path}?p=${page}&page_size=20`
  )
  return unwrap(res, 'Failed to load earnings')
}

export function listResellerSettlements(page: number) {
  return resellerPage<ResellerSettlementItem>('/api/reseller/settlements', page)
}
export function listResellerSettlementAdjustments(page: number) {
  return resellerPage<ResellerSettlementAdjustment>(
    '/api/reseller/settlements/adjustments',
    page
  )
}
export function listResellerPayouts(page: number) {
  return resellerPage<ResellerPayoutRow>('/api/reseller/payouts', page)
}

export async function updateMyOrgLowBalanceThreshold(
  threshold: number
): Promise<{
  low_balance_threshold: number
  effective_low_balance_threshold: number
}> {
  const res = await api.put<
    ApiResp<{
      low_balance_threshold: number
      effective_low_balance_threshold: number
    }>
  >('/api/organization/low-balance-threshold', { threshold })
  return unwrap(res, 'Failed to update low-balance threshold')
}

export async function updateMyResellerLowBalanceThreshold(
  threshold: number
): Promise<{
  low_balance_threshold: number
  effective_low_balance_threshold: number
}> {
  const res = await api.put<
    ApiResp<{
      low_balance_threshold: number
      effective_low_balance_threshold: number
    }>
  >('/api/reseller/low-balance-threshold', { threshold })
  return unwrap(res, 'Failed to update low-balance threshold')
}

export type DistributorOffer = {
  user_id: number
  email?: string
  id: number
  name: string
  parent_name: string
  percent: number
  expires_at: number
}
export type SubReseller = {
  direct_wallet?: boolean
  sources?: Record<string, string[]>
  catalog?: string[]
  pending_models?: Record<string, number>
  parent_paused: boolean
  pending_percent: number
  pricing_by_model?: boolean
  quoted_models?: string[]
  awaiting_prices?: boolean
  config_version: number
  id: number
  name: string
  status: string
  wallet_quota: number
  rates: Record<string, number>
  cost: number
  sales: number
}

const offersUrl = '/api/organization/distributor-offers'
const childrenUrl = '/api/reseller/children'

export async function requestDistributorManagement(
  reason: string
): Promise<void> {
  assertOk(
    await api.post(`${childrenUrl}/management-request`, { reason }),
    'Distributor operation unavailable'
  )
}

export type DistributorNetworkData = {
  wallet_source?: 'grant' | 'direct' | 'legacy' | ''
  management_request?: {
    status: 'pending' | 'rejected' | 'approved'
    review_note: string
  } | null
  children: SubReseller[]
  pending: DistributorOffer[]
  manage_children: boolean
  wallet_quota: number
  catalog: string[]
  rates: Record<string, number>
}
export async function distributorOffers(): Promise<DistributorOffer[]> {
  return unwrap(
    await api.get<ApiResp<DistributorOffer[]>>(offersUrl),
    'Distributor operation unavailable'
  )
}

export async function resolveDistributorOffer(
  id: number,
  accept: boolean
): Promise<void> {
  assertOk(
    await api.post(offersUrl, { id, accept }),
    'Distributor operation unavailable'
  )
}

export async function listSubResellers(): Promise<DistributorNetworkData> {
  return unwrap(
    await api.get<ApiResp<DistributorNetworkData>>(childrenUrl),
    'Distributor operation unavailable'
  )
}

export type EmailDistributorInvitation = {
  parent_name: string
  name: string
  email: string
  percent: number
  expires_at: number
}
export async function previewEmailDistributorInvitation(
  code: string
): Promise<EmailDistributorInvitation> {
  return unwrap(
    await api.get<ApiResp<EmailDistributorInvitation>>(
      '/api/distributor/invitation',
      { params: { code } }
    ),
    'Distributor operation unavailable'
  )
}
export async function acceptEmailDistributorInvitation(
  code: string
): Promise<void> {
  assertOk(
    await api.post(childrenUrl + '/accept-email', { code }),
    'Distributor operation unavailable'
  )
}

export async function inviteDistributor(
  recipient: { user_id: number } | { email: string },
  name: string
): Promise<void> {
  assertOk(
    await api.post(childrenUrl, { ...recipient, name }),
    'Distributor operation unavailable'
  )
}

export async function cancelDistributorOffer(id: number): Promise<void> {
  assertOk(
    await api.post(childrenUrl + '/cancel', { id }),
    'Distributor operation unavailable'
  )
}

export async function grantDistributor(
  child_id: number,
  quota: number,
  request_id: string
): Promise<void> {
  assertOk(
    await api.post(childrenUrl + '/grant', { child_id, quota, request_id }),
    'Distributor operation unavailable'
  )
}

export type DistributorAction =
  | 'pause'
  | 'resume'
  | 'price'
  | 'wallet_direct'
  | 'wallet_grant'
  | 'models'
  | 'accept_models'
  | 'decline_models'
  | 'accept'
  | 'decline'
  | 'reclaim'
export async function changeDistributor(payload: {
  action: DistributorAction
  models?: Record<string, number>
  confirmed_sources?: Record<string, string[]>
  child_id?: number
  request_id?: string
  quota?: number
  reason?: string
  percent?: number
  config_version?: number
}): Promise<void> {
  assertOk(
    await api.post(childrenUrl + '/manage', payload),
    'Distributor operation unavailable'
  )
}

type DistributorMember = {
  user_id: number
  username: string
  status: string
  created_time: number
}
export async function getDistributorTeam(): Promise<DistributorMember[]> {
  return unwrap(
    await api.get<ApiResp<DistributorMember[]>>('/api/reseller/team'),
    'Distributor operation unavailable'
  )
}

export async function getDistributorPeriod(from: string, to: string) {
  return unwrap(
    await api.get<ApiResp<NonNullable<OrgSelf['month']>>>(
      '/api/reseller/earnings',
      { params: { from, to } }
    ),
    'Failed to load earnings'
  )
}

export type TeamInvitation = {
  id: number
  org_id: number
  user_id: number
  org_name: string
  expires_at: number
}
export async function teamInvitations(sent: boolean) {
  return unwrap(
    await api.get<ApiResp<TeamInvitation[]>>(
      '/api/organization/distributor-team',
      { params: { sent } }
    ),
    'Distributor operation unavailable'
  )
}
export async function manageTeam(
  action: import('@/features/auth/secure-verification/types').DistributorTeamAction,
  proof: string
) {
  assertOk(
    await api.post('/api/organization/distributor-team', action, {
      headers: { 'X-Security-Proof': proof },
    }),
    'Distributor operation unavailable'
  )
}
