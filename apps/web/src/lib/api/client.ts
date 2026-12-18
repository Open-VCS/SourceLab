import {
  type HealthResponse,
  parseHealthResponse,
  parseReadinessResponse,
  type ReadinessResponse,
} from './health';
import { readWithDeadline } from './read-deadline';
import { requestJson, requestResponse } from './request';

// Health endpoints live at /health and /ready on the backend (no /api prefix).
// In dev the Vite proxy forwards /health and /ready directly to the backend.
// In prod the backend serves static assets and API from the same origin.

export const fetchHealth = async (): Promise<HealthResponse> =>
  parseHealthResponse(await requestJson('/health', { errorLabel: 'SourceLab API' }));

export const fetchReadiness = (lifecycle?: AbortSignal): Promise<ReadinessResponse> =>
  readWithDeadline(async (deadline) => {
    const response = await requestResponse('/ready', {
      signal: lifecycle ? AbortSignal.any([lifecycle, deadline]) : deadline,
      cache: 'no-store', redirect: 'error',
    });
    if (response.status !== 200 && response.status !== 503) throw new Error('Unexpected readiness status');
    const result = parseReadinessResponse(await response.json());
    const healthy = result.status === 'healthy';
    const allReady = result.components.every((component) => component.status === 'ready');
    if ((response.status === 200) !== healthy || allReady !== healthy ||
        !result.components.some((component) => component.name === 'database') ||
        new Set(result.components.map((component) => component.name)).size !== result.components.length) {
      throw new Error('Inconsistent readiness response');
    }
    return result;
  }, 'Readiness check timed out');
