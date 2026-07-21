import { dev } from '$app/environment';
import {
  type HealthResponse,
  parseHealthResponse,
  parseReadinessResponse,
  type ReadinessResponse,
} from './health';

const apiPrefix = dev ? '/api' : '';

const requestJson = async (path: string): Promise<unknown> => {
  const response = await fetch(`${apiPrefix}${path}`);
  if (!response.ok) {
    throw new Error(`SourceLab API returned ${response.status}`);
  }
  return response.json();
};

export const fetchHealth = async (): Promise<HealthResponse> =>
  parseHealthResponse(await requestJson('/health'));

export const fetchReadiness = async (): Promise<ReadinessResponse> =>
  parseReadinessResponse(await requestJson('/ready'));
