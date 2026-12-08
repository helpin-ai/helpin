/** Colours for tags and labels that have none stored (new support tags, CRM labels). */
export const TAG_COLOR_PALETTE = [
  '#5e6ad2',
  '#4e8fea',
  '#3daed4',
  '#2da88e',
  '#45a557',
  '#e2564a',
  '#e54e78',
  '#b44ec9',
  '#8b5cf6',
  '#788596',
];

/** `#rrggbb` for a 3- or 6-digit hex colour with or without `#`, otherwise null. */
export function normalizeTagColor(color: string | null | undefined): string | null {
  const value = color?.trim().replace(/^#/, '') ?? '';
  if (/^[0-9a-f]{3}$/i.test(value)) {
    return `#${value.split('').map((digit) => `${digit}${digit}`).join('').toLowerCase()}`;
  }
  return /^[0-9a-f]{6}$/i.test(value) ? `#${value.toLowerCase()}` : null;
}

/** The same name always gets the same palette colour. */
export function tagColorFromName(name: string): string {
  let hash = 0;
  for (const char of name.trim().toLowerCase()) {
    hash = (hash * 31 + char.charCodeAt(0)) >>> 0;
  }
  return TAG_COLOR_PALETTE[hash % TAG_COLOR_PALETTE.length];
}
