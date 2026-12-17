import { z } from 'zod';
import { workNumberSchema } from './work-number';

export const relatedIssueSchema = z.object({
  id: z.uuid(),
  number: workNumberSchema,
  title: z.string().min(1),
  state: z.enum(['open', 'closed']),
});

export type RelatedIssue = z.infer<typeof relatedIssueSchema>;
