// Deterministic per-host color: hash the host string into a hue so the same
// host always maps to the same color across the attack map (graph nodes,
// badges, detail sheet), without maintaining a manual palette.
export function hostColor(host: string): string {
  const hash = [...host].reduce((h, c) => (h * 31 + c.charCodeAt(0)) | 0, 0);
  const hue = Math.abs(hash) % 360;
  return `hsl(${hue}, 65%, 55%)`;
}
