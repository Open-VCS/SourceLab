import { z } from 'zod';

export const listPageSchema = <Item extends z.ZodType>(item: Item) => z.object({
  items: z.array(item),
  total: z.int().nonnegative(),
  page: z.int().nonnegative(),
  per_page: z.int().nonnegative(),
  total_pages: z.int().nonnegative(),
});
