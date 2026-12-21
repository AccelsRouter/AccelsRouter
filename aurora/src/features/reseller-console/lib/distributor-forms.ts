import { z } from 'zod'
import { quotaFromUSD } from '@/lib/currency'

export const rate = z
  .string()
  .regex(/^\d+$/)
  .refine((s) => Number(s) >= 1 && Number(s) <= 200)
export const invitation = z.object({
  user: z
    .string()
    .regex(/^\d+$/)
    .refine((s) => Number(s) > 0 && Number.isSafeInteger(Number(s))),
  name: z
    .string()
    .trim()
    .regex(/^[\p{L}\p{Nd} _-]{3,64}$/u),
  rate,
})
export const amount = z.object({
  usd: z.string().refine((s) => {
    const n = quotaFromUSD(Number(s))
    return Number.isFinite(Number(s)) && Number.isSafeInteger(n) && n > 0
  }),
})
export type InviteFields = z.infer<typeof invitation>
export type AmountFields = z.infer<typeof amount>
