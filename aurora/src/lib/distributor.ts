import type { TFunction } from 'i18next'

export function distributorTierLabel(
  parentId: number | undefined,
  t: TFunction
): string {
  return parentId ? t('Tier 2 distributor') : t('Tier 1 distributor')
}
