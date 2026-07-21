import { z } from 'zod';

const healthResponseSchema = z.object({
  status: z.literal('ok'),
  service: z.string().min(1),
});

const readinessResponseSchema = z.object({
  status: z.enum(['ready', 'not_ready']),
  checks: z.record(z.string(), z.enum(['ok', 'error'])).optional(),
});

export type HealthResponse = z.infer<typeof healthResponseSchema>;
export type ReadinessResponse = z.infer<typeof readinessResponseSchema>;

export const parseHealthResponse = (payload: unknown): HealthResponse =>
  healthResponseSchema.parse(payload);

export const parseReadinessResponse = (payload: unknown): ReadinessResponse =>
  readinessResponseSchema.parse(payload);
