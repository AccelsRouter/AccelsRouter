import { z } from 'zod'
import { quotaFromUSD } from '@/lib/currency'

export const rate = z
  .string()
  .regex(/^\d+$/)
  .refine((s) => Number(s) >= 1 && Number(s) <= 200)
export const invitation = z
  .object({
    user: z.string(),
    email: z.string(),
    name: z
      .string()
      .trim()
      .regex(/^[\p{L}\p{Nd} _-]{3,64}$/u),
  })
  .superRefine(({ user, email }, ctx) => {
    if (email) {
      if (email.length > 50 || !z.email().safeParse(email.trim()).success) {
        ctx.addIssue({
          code: 'custom',
          path: ['email'],
          message: 'Invalid email',
        })
      }
      if (user)
        ctx.addIssue({
          code: 'custom',
          path: ['user'],
          message: 'Choose one recipient',
        })
    } else if (
      !/^\d+$/.test(user) ||
      Number(user) <= 0 ||
      !Number.isSafeInteger(Number(user))
    ) {
      ctx.addIssue({
        code: 'custom',
        path: ['user'],
        message: 'Invalid user ID',
      })
    }
  })
export const managementRequest = z.object({ reason: z.string().trim().max(255) })
export type ManagementRequestFields = z.infer<typeof managementRequest>

export const amount = z.object({
  usd: z.string().refine((s) => {
    const n = quotaFromUSD(Number(s))
    return Number.isFinite(Number(s)) && Number.isSafeInteger(n) && n > 0
  }),
})
export type InviteFields = z.infer<typeof invitation>
export type AmountFields = z.infer<typeof amount>
