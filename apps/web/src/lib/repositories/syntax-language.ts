const aliases: ReadonlyMap<string, string> = new Map([
  ['js', 'javascript'], ['mjs', 'javascript'], ['cjs', 'javascript'], ['jsx', 'javascript'], ['javascript', 'javascript'],
  ['ts', 'typescript'], ['mts', 'typescript'], ['cts', 'typescript'], ['tsx', 'typescript'], ['typescript', 'typescript'],
  ['py', 'python'], ['pyw', 'python'], ['python', 'python'],
  ['go', 'go'], ['rs', 'rust'], ['rust', 'rust'],
  ['c', 'cpp'], ['h', 'cpp'], ['cc', 'cpp'], ['hh', 'cpp'], ['hpp', 'cpp'], ['hxx', 'cpp'], ['cxx', 'cpp'], ['cpp', 'cpp'], ['c++', 'cpp'],
  ['cs', 'csharp'], ['csharp', 'csharp'], ['c#', 'csharp'], ['java', 'java'],
  ['hlsl', 'cpp'], ['fx', 'cpp'], ['ush', 'cpp'], ['usf', 'cpp'], ['glsl', 'glsl'], ['vert', 'glsl'], ['frag', 'glsl'],
  ['ini', 'ini'], ['toml', 'ini'], ['cfg', 'ini'], ['uproject', 'json'], ['uplugin', 'json'], ['json', 'json'],
  ['yaml', 'yaml'], ['yml', 'yaml'], ['sql', 'sql'],
  ['bash', 'bash'], ['sh', 'bash'], ['zsh', 'bash'], ['shell', 'bash'],
  ['dockerfile', 'dockerfile'], ['containerfile', 'dockerfile'], ['cmake', 'cmake'],
  ['css', 'css'], ['html', 'xml'], ['htm', 'xml'], ['xml', 'xml'], ['svg', 'xml'],
  ['svelte', 'xml'], ['vue', 'xml'], ['lua', 'lua'], ['ruby', 'ruby'], ['rb', 'ruby'],
]);

export const syntaxLanguage = (tag: string): string | undefined => aliases.get(tag.toLowerCase());

export function syntaxLanguageForPath(path: string): string | undefined {
  const filename = path.split('/').at(-1)?.toLowerCase() ?? '';
  if (filename === 'cmakelists.txt') return 'cmake';
  if (/^(?:containerfile|dockerfile)(?:\.|$)/.test(filename)) return 'dockerfile';
  if (filename === '.bashrc' || filename === '.zshrc') return 'bash';
  const dot = filename.lastIndexOf('.');
  return dot >= 0 ? syntaxLanguage(filename.slice(dot + 1)) : undefined;
}

export type SyntaxToken = { readonly text: string; readonly classes: string };
