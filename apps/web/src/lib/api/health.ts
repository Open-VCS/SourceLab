import { z } from 'zod';

const healthResponseSchema = z.object({
  status: z.literal('healthy'),
  version: z.string().min(1),
});

const readinessResponseSchema = z.object({
  status: z.enum(['healthy', 'degraded', 'unhealthy']),
  version: z.string().min(1),
  components: z.array(
    z.object({
      name: z.string().min(1),
      status: z.enum(['ready', 'not_ready']),
      message: z.string().optional(),
    }),
  ),
});

export type HealthResponse = z.infer<typeof healthResponseSchema>;
export type ReadinessResponse = z.infer<typeof readinessResponseSchema>;

export const parseHealthResponse = (payload: unknown): HealthResponse =>
  healthResponseSchema.parse(payload);

export const parseReadinessResponse = (payload: unknown): ReadinessResponse =>
  readinessResponseSchema.parse(payload);
