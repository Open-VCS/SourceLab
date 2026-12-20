// Lore starts before Vite. Each unset authentication setting independently
// falls back to the browser origin, including the first (discovery) issuer.
export function devEndpoints(apiPort, webPort) {
  const bind = `127.0.0.1:${apiPort}`;
  const backend = `http://${bind}`;
  return {
    SOURCELAB_API_BIND: bind,
    SOURCELAB_PUBLIC_URL: `http://127.0.0.1:${webPort}`,
    SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER: backend,
    SOURCELAB_LORE_AUTH_ISSUER: backend,
    SOURCELAB_LORE_AUTH_URL: backend,
    SOURCELAB_LORE_AUTH_JWKS_URL: `${backend}/.well-known/jwks.json`,
  };
}
