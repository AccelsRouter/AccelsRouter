import type { ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { parseRatePercent } from '@/lib/wholesale-ratio'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group'

export function DistributorRateInput(
  props: ComponentProps<'input'> & { value: string }
) {
  const { t } = useTranslation()
  const invalid =
    !!props.value.trim() && !Number.isFinite(parseRatePercent(props.value))
  return (
    <InputGroup className={props.className}>
      <InputGroupInput
        inputMode='numeric'
        placeholder='100'
        aria-label={t('Discount (% of list price)')}
        {...props}
        className='min-w-0 px-1.5 text-right text-xs tabular-nums'
        aria-invalid={invalid || props['aria-invalid']}
        title={t('Enter a whole percentage from 1 to 200')}
      />
      <InputGroupAddon align='inline-end' className='pr-1.5 text-xs'>
        %
      </InputGroupAddon>
    </InputGroup>
  )
}
