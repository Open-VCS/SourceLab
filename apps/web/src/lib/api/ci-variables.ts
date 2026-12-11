import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const ciVariableKind = z.enum(['variable', 'file']);
export const ciVariableVisibility = z.enum(['visible', 'masked', 'masked_and_hidden']);
const definition = z.object({
  kind: ciVariableKind,
  visibility: ciVariableVisibility,
  protected: z.boolean(),
  expand: z.boolean(),
  description: z.string().optional(),
  value: z.string().optional(),
});
const view = definition.extend({ key: z.string().regex(/^[A-Z_][A-Z0-9_]{0,127}$/) }).refine(
  (row) => row.visibility === 'masked_and_hidden' ? row.value === undefined : row.value !== undefined,
);
export type CIVariableInput = z.infer<typeof definition>;
export type CIVariable = z.infer<typeof view>;

const endpoint = (id: string, key?: string) => `/api/v1/repos/${encodeURIComponent(id)}/ci-variables${key ? '/' + encodeURIComponent(key) : ''}`;

export async function fetchCIVariables(id: string, signal: AbortSignal): Promise<CIVariable[]> {
  return z.object({ items: z.array(view).max(64) }).parse(await requestJson(endpoint(id), {
    cache: 'no-store', signal, errorLabel: 'CI/CD variables API',
  })).items;
}

export async function saveCIVariable(id: string, key: string, input: CIVariableInput, signal: AbortSignal): Promise<CIVariable> {
  const row = view.parse(await requestJson(endpoint(id, key), {
    method: 'PUT', cache: 'no-store', signal, headers: mutationHeaders(),
    body: JSON.stringify(definition.parse(input)), errorLabel: 'CI/CD variables API',
  }));
  if (row.key !== key) throw new Error('The saved variable did not match the requested key.');
  return row;
}

export async function deleteCIVariable(id: string, key: string, signal: AbortSignal): Promise<void> {
  await requestJson(endpoint(id, key), {
    method: 'DELETE', cache: 'no-store', signal, headers: mutationHeaders(), errorLabel: 'CI/CD variables API',
  });
}
