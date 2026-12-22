import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../../../', import.meta.url));

export default function prepareUnreal() {
  if (process.env.SOURCELAB_TEST_UNREAL_FIXTURES || process.env.SOURCELAB_TEST_NODE_CONFLICT_ASSETS || process.env.SOURCELAB_TEST_REQUIRE_UNREAL) {
    throw new Error('External Unreal fixture settings are no longer supported. Unset the legacy fixture variables before running tests.');
  }
  if (process.env.SOURCELAB_TEST_REQUIRE_UNREAL_WASM !== '1') return;
  if (!existsSync(join(root, 'apps/web/static/unreal-metadata.wasm'))) {
    execFileSync('bash', [join(root, 'scripts/build-unreal-metadata-wasm.sh')], { cwd: root, stdio: 'inherit' });
  }
}
