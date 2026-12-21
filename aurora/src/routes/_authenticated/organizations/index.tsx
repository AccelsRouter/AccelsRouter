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
import { z } from 'zod'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { useAuthStore } from '@/stores/auth-store'
import { ROLE } from '@/lib/roles'
import { customerSections } from '@/components/layout/config/admin-workspace'
import { OrganizationsAdmin } from '@/features/organizations-admin'

// Organizations (enterprises, distributors, their customers) are business
// objects administered like channels and users, so the page lives in the
// admin area and is open to every admin — not only the super admin who owns
// system settings. The backing API (/api/admin/organizations) is AdminAuth.
export const Route = createFileRoute('/_authenticated/organizations/')({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()

    if (!auth.user || auth.user.role < ROLE.ADMIN) {
      throw redirect({
        to: '/403',
      })
    }
  },
  validateSearch: z.object({
    section: z.enum(customerSections).optional().catch(undefined),
    orgId: z.number().int().positive().optional().catch(undefined),
  }),
  component: OrganizationPage,
})

function OrganizationPage() {
  const { section = 'directory', orgId } = Route.useSearch()
  return (
    <OrganizationsAdmin
      key={section + '-' + orgId}
      section={section}
      orgId={orgId}
    />
  )
}
