import type { PageLoad } from './$types';

export const prerender = false;
export const load: PageLoad = ({ url }) => ({ project: url.searchParams.get('project'), template: url.searchParams.get('template') });
