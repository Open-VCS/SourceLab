import {
  type HealthResponse,
  parseHealthResponse,
  parseReadinessResponse,
  type ReadinessResponse,
} from './health';
import { requestJson } from './request';

// Health endpoints live at /health and /ready on the backend (no /api prefix).
// In dev the Vite proxy forwards /health and /ready directly to the backend.
// In prod the backend serves static assets and API from the same origin.

export const fetchHealth = async (): Promise<HealthResponse> =>
  parseHealthResponse(await requestJson('/health', { errorLabel: 'VersionLab API' }));

export const fetchReadiness = async (): Promise<ReadinessResponse> =>
  parseReadinessResponse(await requestJson('/ready', { allowNonOk: true, errorLabel: 'VersionLab API' }));
