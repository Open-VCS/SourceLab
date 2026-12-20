import { z } from 'zod';

// Older servers can omit the ordinal; do not replace it with a fake number.
export const workNumberSchema = z.int().positive().optional();
