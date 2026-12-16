import { z } from 'zod';

import { mutationHeaders } from './csrf';
import {
  assigneeSummarySchema,
  labelSummarySchema,
  milestoneSummarySchema,
} from './labels';
import { requestJson } from './request';
import { workNumberSchema } from './work-number';

export const issueStateSchema = z.enum(['open', 'closed']);
export const issueSortSchema = z.enum(['created', 'title']);
export const issueOrderSchema = z.enum(['asc', 'desc']);

export const issueResponseSchema = z.object({
  id: z.uuid(),
  number: workNumberSchema,
  repository_id: z.uuid(),
  title: z.string().min(1),
  body: z.string(),
  state: issueStateSchema,
  author_id: z.uuid(),
  author_username: z.string().default(''),
  created_at: z.string(),
  updated_at: z.string(),
  closed_at: z.string().nullable().optional(),
  labels: z.array(labelSummarySchema).default([]),
  milestone: milestoneSummarySchema.nullable().default(null),
  assignees: z.array(assigneeSummarySchema).default([]),
  comments_count: z.number().int().nonnegative().default(0),
  can_close: z.boolean().optional(),
  can_delete: z.boolean().optional(),
});

export const issuePageSchema = z.object({
  items: z.array(issueResponseSchema),
  total: z.number().int().nonnegative(),
  page: z.number().int().nonnegative(),
  per_page: z.number().int().nonnegative(),
  total_pages: z.number().int().nonnegative(),
});

export const commentResponseSchema = z.object({
  id: z.uuid(),
  issue_id: z.uuid(),
  author_username: z.string().optional(),
  body: z.string(),
  created_at: z.string(),
});

export const commentPageSchema = z.object({
  items: z.array(commentResponseSchema),
  total: z.number().int().nonnegative(),
  page: z.number().int().nonnegative(),
  per_page: z.number().int().nonnegative(),
  total_pages: z.number().int().nonnegative(),
});

export const userIssuesResponseSchema = z.array(issueResponseSchema);

export const createIssueInputSchema = z.object({
  title: z.string().min(1).max(255),
  body: z.string(),
  label_ids: z.array(z.uuid()).max(100).optional(),
  milestone_id: z.uuid().nullable().optional(),
  assignee_ids: z.array(z.uuid()).max(100).optional(),
});

export const updateIssueInputSchema = z.object({
  title: z.string().min(1).max(255),
  body: z.string(),
  state: issueStateSchema,
});

export const createCommentInputSchema = z.object({
  body: z.string().min(1),
});

export const updateCommentInputSchema = z.object({
  body: z.string().min(1),
});

export type IssueResponse = z.infer<typeof issueResponseSchema>;
export type IssuePage = z.infer<typeof issuePageSchema>;
export type CommentResponse = z.infer<typeof commentResponseSchema>;
export type CommentPage = z.infer<typeof commentPageSchema>;
export type UserIssuesResponse = z.infer<typeof userIssuesResponseSchema>;
export type Issue = IssueResponse;
export type IssueComment = CommentResponse;
export type IssueState = z.infer<typeof issueStateSchema>;
export type IssueSort = z.infer<typeof issueSortSchema>;
export type IssueOrder = z.infer<typeof issueOrderSchema>;
export type CreateIssueInput = z.infer<typeof createIssueInputSchema>;
export type UpdateIssueInput = z.infer<typeof updateIssueInputSchema>;
export type CreateCommentInput = z.infer<typeof createCommentInputSchema>;
export type UpdateCommentInput = z.infer<typeof updateCommentInputSchema>;

export type IssueListOptions = {
  state?: IssueState;
  q?: string;
  labels?: string[];
  milestone?: string | 'none';
  assignee?: string | 'none';
  sort?: IssueSort;
  order?: IssueOrder;
  page?: number;
  perPage?: number;
};

export type CommentListOptions = {
  page?: number;
  perPage?: number;
};

const repositoryIssuesPath = (repositoryId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/issues`;

const repositoryIssuePath = (repositoryId: string, issueId: string): string =>
  `${repositoryIssuesPath(repositoryId)}/${encodeURIComponent(issueId)}`;

const issueCommentsPath = (issueId: string): string =>
  `/api/v1/issues/${encodeURIComponent(issueId)}/comments`;

const commentPath = (commentId: string): string =>
  `/api/v1/comments/${encodeURIComponent(commentId)}`;

const paginationQuery = (
  options: IssueListOptions | CommentListOptions,
): string => {
  const query = new URLSearchParams();
  if ('state' in options && options.state) query.set('state', options.state);
  if ('q' in options && options.q) query.set('q', options.q);
  if ('labels' in options && options.labels && options.labels.length > 0) {
    query.set('labels', options.labels.join(','));
  }
  if ('milestone' in options && options.milestone) {
    query.set('milestone', options.milestone);
  }
  if ('assignee' in options && options.assignee) {
    query.set('assignee', options.assignee);
  }
  if ('sort' in options && options.sort) query.set('sort', options.sort);
  if ('order' in options && options.order) query.set('order', options.order);
  if (options.page !== undefined) query.set('page', String(options.page));
  if (options.perPage !== undefined) {
    query.set('per_page', String(options.perPage));
  }
  const value = query.toString();
  return value ? `?${value}` : '';
};

export const fetchUserIssues = async (): Promise<UserIssuesResponse> => {
  const payload = await requestJson('/api/v1/user/issues', {
    errorLabel: 'Issue API',
  });
  return userIssuesResponseSchema.parse(payload);
};

export const listRepositoryIssues = async (
  repositoryId: string,
  options: IssueListOptions = {},
  signal?: AbortSignal,
): Promise<IssuePage> => {
  const payload = await requestJson(
    `${repositoryIssuesPath(repositoryId)}${paginationQuery(options)}`,
    { errorLabel: 'Issue API', signal },
  );
  return issuePageSchema.parse(payload);
};

export const getRepositoryIssue = async (
  repositoryId: string,
  issueId: string,
): Promise<IssueResponse> => {
  const payload = await requestJson(
    repositoryIssuePath(repositoryId, issueId),
    { errorLabel: 'Issue API' },
  );
  return issueResponseSchema.parse(payload);
};

export const createRepositoryIssue = async (
  repositoryId: string,
  input: CreateIssueInput,
): Promise<IssueResponse> => {
  const body = createIssueInputSchema.parse(input);
  const payload = await requestJson(repositoryIssuesPath(repositoryId), {
    method: 'POST',
    body: JSON.stringify(body),
    headers: mutationHeaders(),
    errorLabel: 'Issue API',
  });
  return issueResponseSchema.parse(payload);
};

export const updateRepositoryIssue = async (
  repositoryId: string,
  issueId: string,
  input: UpdateIssueInput,
): Promise<IssueResponse> => {
  const body = updateIssueInputSchema.parse(input);
  const payload = await requestJson(
    repositoryIssuePath(repositoryId, issueId),
    {
      method: 'PATCH',
      body: JSON.stringify(body),
      headers: mutationHeaders(),
      errorLabel: 'Issue API',
    },
  );
  return issueResponseSchema.parse(payload);
};

export const closeRepositoryIssue = async (
  repositoryId: string,
  issueId: string,
): Promise<IssueResponse> => {
  const payload = await requestJson(
    `${repositoryIssuePath(repositoryId, issueId)}/close`,
    {
      method: 'POST',
      headers: mutationHeaders(),
      errorLabel: 'Issue API',
    },
  );
  return issueResponseSchema.parse(payload);
};

export const reopenRepositoryIssue = async (
  repositoryId: string,
  issueId: string,
): Promise<IssueResponse> => {
  const payload = await requestJson(
    `${repositoryIssuePath(repositoryId, issueId)}/reopen`,
    {
      method: 'POST',
      headers: mutationHeaders(),
      errorLabel: 'Issue API',
    },
  );
  return issueResponseSchema.parse(payload);
};

export const deleteRepositoryIssue = async (
  repositoryId: string,
  issueId: string,
): Promise<void> => {
  await requestJson(repositoryIssuePath(repositoryId, issueId), {
    method: 'DELETE',
    headers: mutationHeaders(),
    errorLabel: 'Issue API',
  });
};

export const listIssueComments = async (
  issueId: string,
  options: CommentListOptions = {},
): Promise<CommentPage> => {
  const payload = await requestJson(
    `${issueCommentsPath(issueId)}${paginationQuery(options)}`,
    { errorLabel: 'Comment API' },
  );
  return commentPageSchema.parse(payload);
};

export const createIssueComment = async (
  issueId: string,
  input: CreateCommentInput,
): Promise<CommentResponse> => {
  const body = createCommentInputSchema.parse(input);
  const payload = await requestJson(issueCommentsPath(issueId), {
    method: 'POST',
    body: JSON.stringify(body),
    headers: mutationHeaders(),
    errorLabel: 'Comment API',
  });
  return commentResponseSchema.parse(payload);
};

export const getIssueComment = async (
  commentId: string,
): Promise<CommentResponse> => {
  const payload = await requestJson(commentPath(commentId), {
    errorLabel: 'Comment API',
  });
  return commentResponseSchema.parse(payload);
};

export const updateIssueComment = async (
  commentId: string,
  input: UpdateCommentInput,
): Promise<CommentResponse> => {
  const body = updateCommentInputSchema.parse(input);
  const payload = await requestJson(commentPath(commentId), {
    method: 'PATCH',
    body: JSON.stringify(body),
    headers: mutationHeaders(),
    errorLabel: 'Comment API',
  });
  return commentResponseSchema.parse(payload);
};

export const deleteIssueComment = async (commentId: string): Promise<void> => {
  await requestJson(commentPath(commentId), {
    method: 'DELETE',
    headers: mutationHeaders(),
    errorLabel: 'Comment API',
  });
};
