import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const id = z.string().regex(/^[0-9a-f]{64}$/);
const extension = z.string().regex(/^[a-z][a-z0-9_-]{0,15}$/);
const publisher = z.object({ fingerprint: id, name: z.string().min(1).max(96), trusted: z.boolean() });
const bundle = z.object({
  id, publisher_id: id, manifest_digest: id, installed: z.boolean(), enabled: z.boolean(),
  manifest: z.object({
    schema_version: z.literal(1),
    id: z.string().min(1).max(48),
    version: z.string().min(1).max(14),
    name: z.string().min(1).max(96),
    description: z.string().min(1).max(512),
    hook: z.literal('markdown-extension'),
    extensions: z.array(extension).min(1).max(8),
  }),
});
const catalog = z.object({ publishers: z.array(publisher).max(32), bundles: z.array(bundle).max(64) });

export type AdminPreviewCatalog = z.infer<typeof catalog>;
export type PreviewBundleAction = 'install' | 'enable' | 'disable' | 'uninstall' | 'forget';

const route = '/api/v1/admin/preview-catalog';

export async function listPreviewCatalog(): Promise<AdminPreviewCatalog> {
  return catalog.parse(await requestJson(route, { cache: 'no-store' }));
}

export async function trustPreviewPublisher(name: string, key: string): Promise<void> {
  await requestJson(`${route}/publishers`, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ name, public_key: key }),
  });
}

export async function revokePreviewPublisher(fingerprint: string): Promise<void> {
  await requestJson(`${route}/publishers/${encodeURIComponent(fingerprint)}`, { method: 'DELETE', headers: mutationHeaders() });
}

export async function forgetPreviewPublisher(fingerprint: string): Promise<void> {
  await requestJson(`${route}/publishers/${encodeURIComponent(fingerprint)}/record`, { method: 'DELETE', headers: mutationHeaders() });
}

export async function importPreviewPackage(envelope: string): Promise<void> {
  await requestJson(`${route}/packages`, { method: 'POST', headers: mutationHeaders(), body: envelope });
}

export async function importPreviewPackageURL(url: string, publisher: string): Promise<void> {
  await requestJson(`${route}/packages/import-url`, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ url, publisher_fingerprint: publisher }),
  });
}

export async function changePreviewPackage(id: string, action: PreviewBundleAction): Promise<void> {
  await requestJson(`${route}/packages/${encodeURIComponent(id)}`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ action }),
  });
}

export async function switchPreviewPackageVersion(
  target: AdminPreviewCatalog['bundles'][number],
  current: AdminPreviewCatalog['bundles'][number],
): Promise<void> {
  await requestJson(`${route}/packages/${encodeURIComponent(target.id)}/switch-version`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({
      current_id: current.id,
      current_digest: current.manifest_digest,
      target_digest: target.manifest_digest,
      enabled: current.enabled,
    }),
  });
}
