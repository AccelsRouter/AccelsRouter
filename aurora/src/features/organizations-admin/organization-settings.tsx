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
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { Field } from './organization-fields'
import type { Organization, OrgStatus } from './types'

export function OrganizationSettings(props: {
  permissions?: boolean
  org: Organization | null
  isReseller: boolean
  name: string
  setName: (value: string) => void
  priceGroup: string
  setPriceGroup: (value: string) => void
  remark: string
  setRemark: (value: string) => void
  status: OrgStatus
  setStatus: (value: OrgStatus) => void
  directPay: boolean
  setDirectPay: (value: boolean) => void
  manage: boolean
  setManage: (value: boolean) => void
}) {
  const { t } = useTranslation()
  const permissionFields = (
    <>
      <Field label={t('Status')}>
        <NativeSelect
          className='w-full'
          value={props.status}
          onChange={(e) => props.setStatus(e.target.value as OrgStatus)}
        >
          <NativeSelectOption value='active'>{t('Active')}</NativeSelectOption>
          <NativeSelectOption value='suspended'>
            {t('Suspended')}
          </NativeSelectOption>
        </NativeSelect>
        {props.isReseller && (
          <span className='text-muted-foreground text-xs'>
            {t('Direct-pay customers keep access to their own balance.')}
          </span>
        )}
      </Field>
      {props.isReseller && (
        <label className='border-border/60 flex items-start justify-between gap-3 rounded-md border p-3'>
          <span className='flex flex-col gap-0.5'>
            <span className='text-sm font-medium'>
              {t('Customers may top up directly')}
            </span>
            <span className='text-muted-foreground text-xs'>
              {t(
                'Lets this distributor open customers that pay the platform online themselves. Their calls are charged to their own wallet, and the distributor earns the margin over its wholesale price as commission.'
              )}
            </span>
          </span>
          <Switch
            checked={props.directPay}
            onCheckedChange={(c) => props.setDirectPay(Boolean(c))}
          />
        </label>
      )}
      {props.isReseller && !props.org?.parent_reseller_id && (
        <label className='flex items-center justify-between gap-2 rounded-md border p-3 text-sm'>
          {t('Allow recovery, suspension and rate changes')}
          <Switch checked={props.manage} onCheckedChange={props.setManage} />
        </label>
      )}
      {props.org?.parent_paused && (
        <Badge variant='secondary'>{t('Paused by parent')}</Badge>
      )}
    </>
  )
  const basicFields = (
    <>
      <Field label={t('Name')}>
        <Input
          value={props.name}
          onChange={(e) => props.setName(e.target.value)}
        />
      </Field>
      <Field label={t('Price Group')}>
        <Input
          value={props.isReseller ? 'default' : props.priceGroup}
          onChange={(e) => props.setPriceGroup(e.target.value)}
          disabled={props.isReseller}
          readOnly={props.isReseller}
        />
        {props.isReseller && (
          <span className='text-muted-foreground text-xs'>
            {t(
              'Fixed to "default"; distributor pricing is driven by the wholesale ratio.'
            )}
          </span>
        )}
      </Field>
      {!props.isReseller && permissionFields}
      <Field label={t('Remark')}>
        <Textarea
          value={props.remark}
          onChange={(e) => props.setRemark(e.target.value)}
          rows={2}
        />
      </Field>
    </>
  )

  return props.permissions ? permissionFields : basicFields
}
