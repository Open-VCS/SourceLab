import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { build } from 'esbuild';
import type { Plugin } from 'vite';

const frame = 'isolated-glb.html';
const hash = (value: string) => createHash('sha256').update(value).digest('base64');
const style = `html{color-scheme:light dark}body{margin:0;display:grid;grid-template-rows:1fr auto;height:100dvh}
canvas{width:100%;height:100%;min-height:0;display:block;touch-action:none}
canvas:focus-visible{outline:2px solid Highlight;outline-offset:-3px}
nav:not([hidden]){padding:.35rem .5rem;display:flex;justify-content:center;flex-wrap:wrap;gap:.3rem}
button{font:inherit;padding:.25rem .5rem;min-height:2.2rem;cursor:pointer}`;

async function rendererHTML(): Promise<string> {
  const compiled = await build({
    entryPoints: [fileURLToPath(new URL('./src/lib/glb-renderer.mjs', import.meta.url))],
    bundle: true, write: false, format: 'iife', minify: true, target: 'es2022', legalComments: 'inline',
  });
  const code = compiled.outputFiles[0]?.text;
  if (!code) throw new Error('Isolated renderer bundle is missing.');
  const license = await readFile(new URL('./node_modules/three/LICENSE', import.meta.url), 'utf8');
  if (/<\/script/i.test(code) || license.includes('-->')) throw new Error('Unsafe embedded renderer bundle.');
  return `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; base-uri 'none'; object-src 'none'; connect-src 'none'; img-src 'none'; media-src 'none'; frame-src 'none'; worker-src 'none'; form-action 'none'; script-src 'sha256-${hash(code)}'; style-src 'sha256-${hash(style)}'">
<title>Isolated VersionLab geometry viewer</title><style>${style}</style></head>
<body><canvas tabindex="0" aria-label="3D geometry. Drag to orbit, pinch to zoom, or use arrow keys, plus, minus and Home to reset."></canvas>
<nav aria-label="Geometry view controls" hidden>
<button type="button" value="ArrowLeft" aria-label="Orbit left">←</button><button type="button" value="ArrowRight" aria-label="Orbit right">→</button>
<button type="button" value="ArrowUp" aria-label="Orbit up">↑</button><button type="button" value="ArrowDown" aria-label="Orbit down">↓</button>
<button type="button" value="+" aria-label="Zoom in">+</button><button type="button" value="-" aria-label="Zoom out">−</button>
<button type="button" value="Home">Reset</button></nav>
<script>${code}</script><!--${license}--></body></html>`;
}

export function glbFrame(): Plugin {
  let ssr = false;
  return {
    name: 'versionlab-isolated-glb-frame',
    configResolved(config) { ssr = Boolean(config.build.ssr); },
    configureServer(server) {
      server.middlewares.use(`/${frame}`, (_req, res, next) => {
        void rendererHTML().then((html) => {
          res.setHeader('Content-Type', 'text/html; charset=utf-8');
          res.end(html);
        }, next);
      });
    },
    async generateBundle() {
      if (!ssr) this.emitFile({ type: 'asset', fileName: frame, source: await rendererHTML() });
    },
  };
}
