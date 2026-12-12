import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { withQuery } from './repository-endpoint';
import { requestJson } from './request';

// OIDC device approval (RFC 8628 browser step)

export const deviceScopeSchema = z.enum(['lore:read', 'lore:write']);
export type DeviceScope = z.infer<typeof deviceScopeSchema>;

export const deviceAuthorizationStatusSchema = z.enum([
  'pending',
  'approved',
  'denied',
  'consumed',
  'expired',
]);
export type DeviceAuthorizationStatus = z.infer<typeof deviceAuthorizationStatusSchema>;

export const deviceAuthorizationSchema = z.object({
  user_code: z.string().min(1),
  client_id: z.string().min(1),
  scopes: z.array(deviceScopeSchema),
  status: deviceAuthorizationStatusSchema,
  expires_at: z.string().min(1),
  approval_blocked_reason: z.string().min(1).optional(),
});

export const deviceDecisionSchema = z.object({
  user_code: z.string().min(1),
  status: z.enum(['approved', 'denied']),
});

export type DeviceAuthorization = z.infer<typeof deviceAuthorizationSchema>;
export type DeviceDecision = z.infer<typeof deviceDecisionSchema>;

/** GET /api/v1/auth/device?user_code=... for the signed-in browser user. */
export const fetchDeviceAuthorization = async (
  userCode: string,
): Promise<DeviceAuthorization> => {
  const params = new URLSearchParams({ user_code: userCode });
  const payload = await requestJson(withQuery('/api/v1/auth/device', params), {
    errorLabel: 'Device approval API',
  });
  return deviceAuthorizationSchema.parse(payload);
};

const decideDevice = async (
  action: 'approve' | 'deny',
  userCode: string,
): Promise<DeviceDecision> => {
  const payload = await requestJson(`/api/v1/auth/device/${action}`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ user_code: userCode }),
    errorLabel: 'Device approval API',
  });
  return deviceDecisionSchema.parse(payload);
};

/** POST /api/v1/auth/device/approve */
export const approveDevice = (userCode: string): Promise<DeviceDecision> =>
  decideDevice('approve', userCode);

/** POST /api/v1/auth/device/deny */
export const denyDevice = (userCode: string): Promise<DeviceDecision> =>
  decideDevice('deny', userCode);
