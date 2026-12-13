import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { homedir } from 'node:os';
import { isAbsolute, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../../../', import.meta.url));
const webWasm = join(root, 'apps/web/static/unreal-metadata.wasm');

export default function prepareUnreal() {
  const provided = process.env.SOURCELAB_TEST_UNREAL_FIXTURES;
  if (!provided && process.env.SOURCELAB_TEST_REQUIRE_UNREAL !== '1') return;
  if (provided && !isAbsolute(provided)) {
    throw new Error('SOURCELAB_TEST_UNREAL_FIXTURES must be an absolute path.');
  }
  const cache = process.env.XDG_CACHE_HOME;
  const fixtures = provided ?? join(cache && isAbsolute(cache) ? cache : join(homedir(), '.cache'), 'sourcelab', 'unreal-test-fixtures');
  const script = (name: string, args: string[] = []) =>
    execFileSync('bash', [join(root, 'scripts', name), ...args], { cwd: root, stdio: 'inherit' });
  try {
    if (!provided || !existsSync(webWasm)) script('build-unreal-metadata-wasm.sh');
    if (!provided) script('fetch-unreal-metadata-fixtures.sh', [fixtures]);
    process.env.SOURCELAB_TEST_UNREAL_FIXTURES = fixtures;
  } catch (cause) {
    throw new Error('Unreal browser setup failed. Check the pinned Rust toolchain and WASM target or the fixture download named above.', { cause });
  }
}
