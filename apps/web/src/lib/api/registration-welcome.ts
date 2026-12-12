import { z } from 'zod';
import { requestJson } from './request';

const welcomeSchema = z.object({ markdown: z.string().max(16384) });

export async function readRegistrationWelcome(signal?: AbortSignal): Promise<string> {
  const response = await requestJson('/api/v1/instance/registration-welcome', { cache: 'no-store', signal });
  return welcomeSchema.parse(response).markdown;
}
