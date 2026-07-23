import {
  type HealthResponse,
  parseHealthResponse,
  parseReadinessResponse,
  type ReadinessResponse,
} from './health';

// Health endpoints live at /health and /ready on the backend (no /api prefix).
// In dev the Vite proxy forwards /health and /ready directly to the backend.
// In prod the backend serves static assets and API from the same origin.

export const requestJson = async (
  path: string,
  allowUnhealthyResponse = false,
): Promise<unknown> => {
  const response = await fetch(path);
  if (!response.ok && !allowUnhealthyResponse) {
    throw new Error(`SourceLab API returned ${response.status}`);
  }
  return response.json();
};

export const fetchHealth = async (): Promise<HealthResponse> =>
  parseHealthResponse(await requestJson('/health'));

export const fetchReadiness = async (): Promise<ReadinessResponse> =>
  parseReadinessResponse(await requestJson('/ready', true));
