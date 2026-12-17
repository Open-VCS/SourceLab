import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { repositoryEndpoint } from './repository-endpoint';
import { requestErrorWithStatus, requestJson } from './request';

const kind = z.enum(['text', 'integer', 'boolean', 'date', 'select']);
const choice = z.object({ id: z.uuid(), label: z.string(), archived: z.boolean() });
const definition = z.object({
  id: z.uuid(),
  name: z.string(),
  kind,
  revision: z.int().positive(),
  archived: z.boolean(),
  choices: z.array(choice),
});
const permission = { can_edit: z.boolean(), restriction: z.string() };
const definitions = z.object({
  ...permission,
  fields: z.array(definition),
  limit: z.int().positive(),
  choice_limit: z.int().positive(),
});
const fieldValue = z.object({
  definition,
  revision: z.int().nonnegative(),
  value: z.union([z.string(), z.int(), z.boolean(), z.null()]),
});
const values = z.object({ ...permission, fields: z.array(fieldValue) });
export type IssueFieldKind = z.infer<typeof kind>;
export type IssueFieldDefinition = z.infer<typeof definition>;
export type IssueFieldSettings = z.infer<typeof definitions>;
export type IssueFieldValue = z.infer<typeof fieldValue>;
export type IssueFields = z.infer<typeof values>;
export type IssueFieldDefinitionInput = {
  name: string;
  kind?: IssueFieldKind;
  revision?: number;
  archived?: boolean;
  choices: Array<{ id?: string; label: string; archived: boolean }>;
};

export const issueFieldKindLabels: Record<IssueFieldKind, string> = {
  text: 'Short text', integer: 'Integer', boolean: 'Yes or no', date: 'Date', select: 'Single select',
};
export const issueFieldIntegerLimit = 1_000_000_000;

const valuePath = (repo: string, issue: string) => repositoryEndpoint(repo, `issues/${encodeURIComponent(issue)}/fields`);
const definitionsPath = (repo: string) => repositoryEndpoint(repo, 'issue-fields');
const read = (signal?: AbortSignal) => ({ cache: 'no-store' as const, signal, createError: requestErrorWithStatus });
const write = (method: 'POST' | 'PUT', input: unknown) => ({
  method, headers: mutationHeaders(), body: JSON.stringify(input), createError: requestErrorWithStatus,
});

export async function getIssueFieldSettings(repo: string, signal?: AbortSignal) {
  return definitions.parse(await requestJson(definitionsPath(repo), read(signal)));
}
export async function saveIssueFieldDefinition(repo: string, input: IssueFieldDefinitionInput, id?: string) {
  return definition.parse(await requestJson(
    id ? `${definitionsPath(repo)}/${encodeURIComponent(id)}` : definitionsPath(repo),
    write(id ? 'PUT' : 'POST', input),
  ));
}
export async function getIssueFields(repo: string, issue: string, signal?: AbortSignal) {
  return values.parse(await requestJson(valuePath(repo, issue), read(signal)));
}
export async function saveIssueFieldValue(repo: string, issue: string, field: IssueFieldValue, value: IssueFieldValue['value']) {
  return fieldValue.parse(await requestJson(
    `${valuePath(repo, issue)}/${encodeURIComponent(field.definition.id)}`,
    write('PUT', { definition_revision: field.definition.revision, revision: field.revision, value }),
  ));
}

export function displayedIssueField({ definition: field, value }: IssueFieldValue): string {
  if (value === null) return 'Not set';
  if (typeof value === 'boolean') return value ? 'Yes' : 'No';
  if (field.kind === 'select') {
    const option = field.choices.find(({ id }) => id === value);
    return option ? `${option.label}${option.archived ? ' (archived choice)' : ''}` : 'Unavailable choice';
  }
  return String(value);
}
